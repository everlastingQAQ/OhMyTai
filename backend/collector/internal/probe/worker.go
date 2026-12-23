// Package probe schedules independent, interruptible desktop queries.
// One worker per provider, one pending request, no goroutine per timeout.
package probe

import (
	"context"
	"runtime"
	"sync"

	"ohmytai/backend/collector/internal/native"
)

type Reader[T any] interface {
	Read(context.Context, native.Job) T
	Reset()
}

type request[T any] struct {
	ctx    context.Context
	job    native.Job
	result chan T
}

type worker[T any] chan request[T]

// Apartment must initialize the thread and return its balanced cleanup.
// A nil cleanup means initialization failed. The provider then stays off.
type Apartment func() func()

func start[T any](ctx context.Context, wg *sync.WaitGroup, init Apartment, r Reader[T]) worker[T] {
	jobs := make(worker[T], 1)
	wg.Go(func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		finish := init()
		if finish == nil {
			return
		}
		defer finish()
		defer r.Reset()
		var gate <-chan struct{}
		var prior native.Key
		for {
			select {
			case <-ctx.Done():
				return
			case <-gate:
				r.Reset()
				gate = nil
			case req := <-jobs:
				if req.ctx == nil || gate != req.job.Gate.Done || prior != req.job.Key {
					r.Reset()
					gate = nil
				}
				if req.ctx == nil || req.ctx.Err() != nil {
					continue
				}
				j := req.job
				gate, prior = j.Gate.Done, j.Key
				select {
				case <-gate:
					continue
				default:
				}
				if !j.Current(j.Key) {
					r.Reset()
					continue
				}
				value := r.Read(req.ctx, j)
				if req.ctx.Err() != nil {
					r.Reset()
					continue
				}
				req.result <- value
			}
		}
	})
	return jobs
}

// Replace queued, never in-flight, work. Only the scheduler writes jobs.
func (w worker[T]) submit(req request[T]) {
	select {
	case <-w:
	default:
	}
	w <- req
}
func (w worker[T]) reset() { w.submit(request[T]{}) }
