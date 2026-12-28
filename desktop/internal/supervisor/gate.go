package supervisor

import (
	"context"
	"errors"
	"sync"
	"time"
)

var (
	errGateClosed = errors.New("gate closed")
	errGateBusy   = errors.New("gate busy")
	errGateTime   = errors.New("gate timeout")
)

// readGate serializes report reads for one Store generation: at most one
// read runs and eight wait (docs/windows-collector.md, 报表与数据版本).
// Waiting and reading share one budget. A read that outlives its caller
// keeps its reader token and its slot until it actually returns, so a stuck
// read turns later requests into busy instead of piling up on the single
// SQLite connection. close() refuses new reads and cancels running ones;
// wait() returns only when every read goroutine has returned.
type readGate struct {
	slots  chan struct{}
	reader chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	budget time.Duration
	stall  time.Duration

	mu      sync.Mutex
	closed  bool
	wg      sync.WaitGroup
	onStall func(bool)
}

func newGate(budget, stall time.Duration, onStall func(bool)) *readGate {
	ctx, cancel := context.WithCancel(context.Background())
	return &readGate{slots: make(chan struct{}, 9), reader: make(chan struct{}, 1), ctx: ctx, cancel: cancel,
		budget: budget, stall: stall, onStall: onStall}
}

// read runs fn under the gate. Errors: errGateClosed, errGateBusy (no slot
// or the reader was not free within the budget), errGateTime (the read did
// not finish within the budget; it may still be running), the parent's
// context error, or fn's own error.
func (g *readGate) read(parent context.Context, fn func(context.Context) (any, error)) (any, error) {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return nil, errGateClosed
	}
	select {
	case g.slots <- struct{}{}:
	default:
		g.mu.Unlock()
		return nil, errGateBusy
	}
	g.wg.Add(1)
	g.mu.Unlock()

	ctx, cancel := context.WithTimeout(parent, g.budget)
	defer cancel()
	stop := context.AfterFunc(g.ctx, cancel)
	defer stop()
	failure := func(fallback error) error {
		if err := parent.Err(); err != nil {
			return err
		}
		if g.ctx.Err() != nil {
			return errGateClosed
		}
		return fallback
	}
	release := func() { <-g.slots; g.wg.Done() }
	select {
	case g.reader <- struct{}{}:
	case <-ctx.Done():
		release()
		return nil, failure(errGateBusy)
	}
	if ctx.Err() != nil || g.ctx.Err() != nil {
		<-g.reader
		release()
		return nil, failure(errGateBusy)
	}
	type result struct {
		v   any
		err error
	}
	out := make(chan result, 1)
	go func() {
		defer release()
		defer func() { <-g.reader }()
		// This timer belongs to this read. Join its callback before the next
		// reader can start, even after the caller has stopped waiting.
		if g.stall > 0 && g.onStall != nil {
			notified := make(chan struct{})
			watch := time.AfterFunc(g.stall, func() { g.onStall(true); close(notified) })
			defer func() {
				if !watch.Stop() {
					<-notified
					g.onStall(false)
				}
			}()
		}
		if ctx.Err() != nil {
			return
		}
		v, err := fn(ctx)
		out <- result{v, err}
	}()
	select {
	case r := <-out:
		// Cancellation belongs to the caller. A worker cancelling its own
		// context here could turn every real storage error into a timeout.
		if ctx.Err() != nil || g.ctx.Err() != nil {
			return nil, failure(errGateTime)
		}
		return r.v, r.err
	case <-ctx.Done():
		return nil, failure(errGateTime)
	}
}

// hold counts work that reads the Store without this gate's budget, such as a
// copy of it, among the reads a shutdown waits for.
func (g *readGate) hold() (release func(), ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, false
	}
	g.wg.Add(1)
	return g.wg.Done, true
}

// close refuses new reads and cancels running ones. Idempotent.
func (g *readGate) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	g.cancel()
}

// idle waits up to d for every read to return and reports whether it did.
func (g *readGate) idle(d time.Duration) bool {
	done := make(chan struct{})
	go func() { g.wg.Wait(); close(done) }()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// wait blocks until every read goroutine has returned.
func (g *readGate) wait() { g.wg.Wait() }
