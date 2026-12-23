// Package collector assembles a single-device foreground collector. Importing
// the package never starts observation. The caller owns the activity store.
package collector

import (
	"context"
	"errors"
	"sync"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/recording"
	"ohmytai/backend/collector/internal/timeline"
	"ohmytai/backend/collector/observe"
)

var (
	ErrConfig   = errors.New("collector: invalid configuration")
	ErrSource   = errors.New("collector: observation unavailable")
	ErrWrite    = recording.ErrWrite
	ErrPlatform = errors.New("collector: Windows amd64 required")
)

// Change is a UTC half-open range to reread, including idle evidence.
type Change = recording.Change

// Session owns one observation source and a bounded single-writer queue.
type Session struct {
	cancel         context.CancelFunc
	stopping       <-chan struct{}
	done, written  chan struct{}
	changes        chan Change
	err, writeErr  error
	mu             sync.Mutex
	submit         sync.Mutex // orders accepted sends and queue closure, never used by pause
	paused, closed bool
	gate           chan struct{}
	store          *activity.Store
	clock          timeline.Clock
	reset          bool
	queue          chan timeline.Span
	writer         *activity.WriteHandle
	pending        *recording.Pending
	sourceFault    bool
}

// StartSource is the platform-independent entry point for a trusted source,
// including deterministic replay. Only this session should write to store.
func StartSource(parent context.Context, store *activity.Store, source observe.Source, paused bool) (*Session, error) {
	if store == nil || source == nil {
		return nil, ErrConfig
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	writer, err := store.Writer()
	// Historically a closed store reports ErrWrite asynchronously on the
	// first complete observation. A second live writer is refused immediately.
	if err != nil && err != activity.ErrClosed {
		return nil, ErrWrite
	}
	ctx, cancel := context.WithCancel(parent)
	s := &Session{writer: writer, pending: recording.NewPending(recording.MaxSeconds, recording.MaxBytes), cancel: cancel, stopping: ctx.Done(), store: store, paused: paused, gate: make(chan struct{}),
		done: make(chan struct{}), written: make(chan struct{}), changes: make(chan Change, 1), queue: make(chan timeline.Span, 32)}
	go s.run(ctx, source)
	return s, nil
}

func (s *Session) run(ctx context.Context, source observe.Source) {
	defer close(s.done)
	finished := make(chan error, 1)
	go func() {
		err := source.Run(ctx, input{s})
		s.shutdown()
		finished <- err
	}()
	// Cancellation closes admission even when the source is still waiting for
	// an uninterruptible provider. Serialize the close with accepted sends.
	go func() {
		<-ctx.Done()
		s.shutdown()
		s.submit.Lock()
		close(s.queue)
		s.submit.Unlock()
	}()
	s.writeErr = s.drain()
	close(s.changes)
	close(s.written)
	err := <-finished
	s.err = s.writeErr
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ctx.Err()) {
		s.mu.Lock()
		s.sourceFault = true
		s.mu.Unlock()
		if s.err == nil {
			s.err = ErrSource
		}
	}
}

func (s *Session) drain() error {
	received := make(chan struct{})
	go func() {
		for group := range s.queue {
			s.pending.Push(group)
		}
		s.pending.End()
		close(received)
	}()
	stopWatch := make(chan struct{})
	watched := make(chan struct{})
	go func() { defer close(watched); s.watch(stopWatch) }()
	var writer recording.Handle
	if s.writer != nil {
		writer = s.writer
	}
	s.pending.Run(writer, func(b recording.Batch) {
		s.notify(b.Change(s.store.Activity().DataVersion))
	})
	// A permanent failure can end the writer before the source. Revoke the
	// gate, then count every accepted group still in the ingress channel.
	s.shutdown()
	<-received
	close(stopWatch)
	<-watched
	if s.writer != nil {
		s.writer.Release()
	}
	return s.pending.Finish()
}

func (s *Session) notify(c Change) {
	select {
	case prev := <-s.changes:
		if prev.Start.Before(c.Start) {
			c.Start = prev.Start
		}
		if prev.End.After(c.End) {
			c.End = prev.End
		}
	default:
	}
	s.changes <- c
}

// Changes coalesces unread invalidations. There is one consumer, the host.
func (s *Session) Changes() <-chan Change { return s.changes }

// Done closes only after the writer and the source, including all native
// workers, have finished. The host may then close the Store.
func (s *Session) Done() <-chan struct{} { return s.done }
func (s *Session) Wait() error           { <-s.done; return s.err }
func (s *Session) Stop() error           { s.shutdown(); return s.Wait() }

func (s *Session) shutdown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		s.clock = timeline.Clock{}
		close(s.gate)
		s.cancel()
	}
}

// WaitWrites waits for the final write result only. The source may still
// own resources and use policy lookups. Wait for Done before closing Store.
func (s *Session) WaitWrites(ctx context.Context) error {
	if err := wait(ctx, s.written); err != nil {
		return err
	}
	return s.writeErr
}

// WaitContext waits for actual completion without initiating a stop.
func (s *Session) WaitContext(ctx context.Context) error {
	if err := wait(ctx, s.done); err != nil {
		return err
	}
	return s.err
}

// StopContext stops admission and starts draining, even if ctx has expired.
// A timeout limits only the caller's wait. Cleanup continues until Done.
func (s *Session) StopContext(ctx context.Context) error {
	s.shutdown()
	return s.WaitContext(ctx)
}

func wait(ctx context.Context, done <-chan struct{}) error {
	select {
	case <-done:
		return nil
	default:
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Pause and Resume invalidate all outstanding samples synchronously. The
// host persists the preference and supplies it on the next start.
func (s *Session) Pause()       { s.setPaused(true) }
func (s *Session) Resume()      { s.setPaused(false) }
func (s *Session) Paused() bool { return input{s}.Gate().Paused }

func (s *Session) setPaused(paused bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.paused == paused {
		return
	}
	close(s.gate)
	s.gate = make(chan struct{})
	s.reset = true
	s.paused = paused
}

type input struct{ *Session }

// EndObservations starts the normal drain without waiting for the source
// to release its providers. Only the existing queue owner closes the queue.
func (s input) EndObservations() { s.shutdown() }

func (s input) Gate() observe.Gate {
	s.mu.Lock()
	defer s.mu.Unlock()
	return observe.Gate{Paused: s.paused, Done: s.gate}
}

func (s input) Submit(g observe.Gate, sample observe.Sample) bool {
	return s.SubmitWindow(g, sample, false)
}

func (s input) SubmitWindow(g observe.Gate, sample observe.Sample, changed bool) bool {
	s.submit.Lock()
	defer s.submit.Unlock()
	s.mu.Lock()
	select {
	case <-s.stopping:
		s.mu.Unlock()
		return false
	default:
	}
	if s.closed {
		s.mu.Unlock()
		return false
	}
	if g.Done != s.gate {
		s.mu.Unlock()
		return true
	}
	p := recording.Filter(s.store, sample, s.paused, s.reset)
	p.Changed = changed
	s.reset = false
	groups := s.clock.Push(p)
	s.mu.Unlock()
	// Keep the submit lock across both sends. Shutdown must drain all
	// seconds closed by this accepted sample, even across UTC midnight.
	for _, group := range groups {
		s.queue <- group
	}
	return true
}
