// Package simulate runs the probe of the Windows source over a foreground the
// caller states, on any system: the same choice of program, site and second
// as on the desktop, without a window. For tests and the development bridge;
// the program that ships does not import it.
package simulate

import (
	"context"
	"sync/atomic"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/internal/probe"
	"ohmytai/backend/collector/observe"
)

// Window is what has the foreground. Focus changes when the same window gets
// it again.
type Window struct {
	Executable string
	PID        uint32
	Born       uint64
	HWND       uintptr
	Focus      uint64
}

// Frame is one reading. The sample's App and Browser are filled in from the
// window.
type Frame struct {
	Window Window
	Sample observe.Sample
}

// Source reads frames until the session ends or frames closes. cfg is the one
// collector.Start takes: Resolve names the program, Website the site.
func Source(store *activity.Store, cfg collector.Config, frames <-chan Frame) observe.Source {
	return &source{store: store, cfg: cfg, frames: frames}
}

type source struct {
	store    *activity.Store
	cfg      collector.Config
	frames   <-chan Frame
	revision atomic.Uint64
}

type none struct{}

func (none) Read(context.Context, native.Job) bool { return false }
func (none) Reset()                                {}

type nowhere struct{}

func (nowhere) Read(context.Context, native.Job) native.Site { return native.Site{} }
func (nowhere) Reset()                                       {}

func (s *source) Run(ctx context.Context, sink observe.Sink) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pipeline := probe.Pipeline{
		Media: none{}, Sites: nowhere{}, Website: s.cfg.Website,
		Init: func() func() { return func() {} },
		Check: func(app, domain string) probe.Decision {
			policy, restricted, err := s.store.ForegroundPolicy(app, domain)
			return probe.Decision{Invalid: err != nil, Excluded: policy == activity.Exclude, Restricted: restricted, InputOnly: policy == activity.InputOnly}
		},
		Current: func(k native.Key) bool { return k.Revision == s.revision.Load() },
	}
	out := make(chan native.Frame)
	go func() {
		defer close(out)
		var last Window
		for {
			var f Frame
			var open bool
			select {
			case <-ctx.Done():
				return
			case f, open = <-s.frames:
				if !open {
					return
				}
			}
			if f.Window != last {
				last = f.Window
				s.revision.Add(1)
			}
			next := native.Frame{Gate: sink.Gate(), Sample: f.Sample}
			key := native.Key{HWND: f.Window.HWND, PID: f.Window.PID, Born: f.Window.Born, Revision: s.revision.Load()}
			if f.Window.Executable != "" && !next.Gate.Paused {
				at := collector.Foreground{Executable: f.Window.Executable}
				at.Key = key
				if app := s.cfg.Match(s.store, at); app != "" {
					next.Sample.App = app
					next.Target = native.Target{Key: key, Program: &native.Program{Executable: f.Window.Executable, App: app}}
				}
			}
			select {
			case out <- next:
			case <-ctx.Done():
				return
			}
		}
	}()
	pipeline.Run(ctx, out, sink)
	return ctx.Err()
}
