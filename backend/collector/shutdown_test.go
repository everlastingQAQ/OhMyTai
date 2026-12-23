package collector_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/backend/collector"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/internal/probe"
	"ohmytai/backend/collector/observe"
)

type reader[T any] func(context.Context, native.Job) T

func (f reader[T]) Read(ctx context.Context, j native.Job) T { return f(ctx, j) }
func (reader[T]) Reset()                                     {}

type tapped struct {
	observe.Sink
	submitted chan struct{}
}

func (t tapped) Submit(g observe.Gate, p observe.Sample) bool {
	ok := t.Sink.Submit(g, p)
	t.submitted <- struct{}{}
	return ok
}
func await[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(4 * time.Second):
		t.Fatal("timed out")
	}
	var zero T
	return zero
}

func blockedPipeline(started chan<- struct{}, release <-chan struct{}, workers *atomic.Int32) probe.Pipeline {
	return probe.Pipeline{
		Init: func() func() { workers.Add(1); return func() { workers.Add(-1) } },
		Media: reader[bool](func(ctx context.Context, _ native.Job) bool {
			close(started)
			<-ctx.Done()
			<-release // provider ignores cancellation
			return true
		}),
		Sites:   reader[native.Site](func(context.Context, native.Job) native.Site { return native.Site{} }),
		Check:   func(string, string) probe.Decision { return probe.Decision{} },
		Current: func(native.Key) bool { return true },
	}
}

func TestDrainBeforeBlockedReaderReleases(t *testing.T) {
	for _, path := range []string{"stop", "parent", "write error", "concurrent"} {
		t.Run(path, func(t *testing.T) {
			store := open(t, ":memory:", rules())
			var want error
			if path == "write error" {
				// Use a failed store before starting, never close a live collector's store.
				if err := store.Close(); err != nil {
					t.Fatal(err)
				}
				want = collector.ErrWrite
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			frames := make(chan native.Frame, 4)
			started, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			var workers atomic.Int32
			pipe := blockedPipeline(started, release, &workers)
			sink := make(chan observe.Sink, 1)
			submitted := make(chan struct{}, 4)
			session, err := collector.StartSource(ctx, store, source(func(ctx context.Context, k observe.Sink) error {
				sink <- k
				pipe.Run(ctx, frames, tapped{k, submitted})
				return ctx.Err()
			}), false)
			if err != nil {
				t.Fatal(err)
			}
			k := await(t, sink)
			g := k.Gate()
			base := time.Now().UTC()
			if base.Hour() == 23 && base.Minute() == 59 && base.Second() > 55 {
				base = base.Add(5 * time.Second)
			}
			for i := 0; i < 3; i++ {
				prog := &native.Program{App: "Editor"}
				if i == 0 {
					prog.MediaIDs = []string{"synthetic"}
				}
				frames <- native.Frame{Gate: g, Sample: sample(base, i), Target: native.Target{Program: prog}}
				if i == 0 {
					await(t, started)
				}
			}
			if want == nil {
				for range 3 {
					await(t, submitted)
				}
			}
			timeout, expire := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer expire()
			switch path {
			case "parent":
				cancel()
			case "stop":
				if err := session.StopContext(timeout); err != context.DeadlineExceeded {
					t.Fatal("premature stop", err)
				}
			case "concurrent":
				var wg sync.WaitGroup
				for i := range 12 {
					wg.Go(func() {
						if i%2 == 0 {
							cancel()
						} else {
							session.Pause()
							session.Resume()
						}
						if err := session.StopContext(timeout); err != context.DeadlineExceeded {
							t.Error("premature stop", err)
						}
					})
				}
				wg.Wait()
			}
			wait, abort := context.WithTimeout(t.Context(), 3*time.Second)
			defer abort()
			if err := session.WaitWrites(wait); err != want {
				t.Fatal("write result", err)
			}
			await(t, g.Done)
			if k.Submit(g, sample(base, 3)) {
				t.Fatal("admission open after drain")
			}
			if err := session.WaitContext(timeout); err != context.DeadlineExceeded {
				t.Fatal("premature completion", err)
			}
			select {
			case <-session.Done():
				t.Fatal("done with outstanding resources")
			default:
			}
			if workers.Load() < 1 {
				t.Fatal("released an active provider")
			}
			if want == nil {
				if day(t, store, base).Unified.TotalSeconds != 1 {
					t.Fatal("tail missing before release")
				}
				if _, ok := <-session.Changes(); !ok {
					t.Fatal("no notification")
				}
			} else if _, ok := <-session.Changes(); ok {
				t.Fatal("failure announced as commit")
			}
			unblock()
			if err := session.WaitContext(wait); err != want {
				t.Fatal("final result", err)
			}
			if workers.Load() != 0 || session.Stop() != want || session.Wait() != want {
				t.Fatal("incomplete cleanup")
			}
		})
	}
}

// The pump can end without the host requesting a stop. Closing frames
// interrupts the last query, but its frame must still close the prior second.
func TestPumpEndsBeforeReaderReleases(t *testing.T) {
	for _, path := range []string{"failure", "natural", "buffered", "write error"} {
		t.Run(path, func(t *testing.T) {
			store := open(t, ":memory:", rules())
			first, wantSeconds := -1, int64(2)
			var writeErr error
			pumpErr, finalErr := errors.New("synthetic pump failure"), collector.ErrSource
			switch path {
			case "natural":
				pumpErr, finalErr = nil, nil
			case "buffered":
				wantSeconds++ // a pending frame must run before admission closes
			case "write error":
				// Only the final frame triggers a write. Never close a live store.
				if err := store.Close(); err != nil {
					t.Fatal(err)
				}
				first, writeErr, finalErr = 1, collector.ErrWrite, collector.ErrWrite
			}

			frames := make(chan native.Frame, 4)
			entered, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			var workers atomic.Int32
			p := blockedPipeline(entered, release, &workers)
			sink := make(chan observe.Sink, 1)
			h, err := collector.StartSource(t.Context(), store, source(func(ctx context.Context, k observe.Sink) error {
				sink <- k
				p.Run(ctx, frames, k)
				return pumpErr
			}), false)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { unblock(); h.Stop() }()
			k := await(t, sink)
			gate := k.Gate()
			base := time.Now().UTC()
			if base.Add(3*time.Second).Day() != base.Add(-time.Second).Day() {
				base = base.Add(5 * time.Second)
			}
			send := func(i int) {
				program := &native.Program{App: "Editor"}
				if i == 2 {
					program.MediaIDs = []string{"synthetic"}
				}
				frames <- native.Frame{Gate: gate, Sample: sample(base, i), Target: native.Target{Program: program}}
			}
			for i := first; i <= 2; i++ {
				send(i)
			}
			await(t, entered)
			if path == "buffered" {
				send(3)
			}
			close(frames)

			wait, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if got := h.WaitWrites(wait); got != writeErr {
				t.Fatal("write result before release", got)
			}
			if k.Submit(gate, sample(base, 4)) || k.Submit(k.Gate(), sample(base, 4)) {
				t.Fatal("accepted late sample")
			}
			notices := 0
			for range h.Changes() {
				notices++
			}
			if writeErr == nil {
				if notices != 1 || day(t, store, base).Unified.TotalSeconds != wantSeconds {
					t.Fatal("missing or duplicate tail")
				}
			} else if notices != 0 {
				t.Fatal("failed write announced")
			}
			limit, expire := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer expire()
			if h.WaitContext(limit) != context.DeadlineExceeded || workers.Load() != 1 {
				t.Fatal("premature completion")
			}
			unblock()
			if h.WaitContext(wait) != finalErr || workers.Load() != 0 || h.WaitWrites(wait) != writeErr {
				t.Fatal("wrong error or incomplete cleanup")
			}
			if writeErr == nil && day(t, store, base).Unified.TotalSeconds != wantSeconds {
				t.Fatal("late write after release")
			}
		})
	}
}
