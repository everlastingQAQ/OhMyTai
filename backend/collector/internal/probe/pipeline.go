package probe

import (
	"context"
	"sync"
	"time"

	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

// Decision comes from the host's frozen activity rules.
type Decision struct{ Excluded, Restricted, InputOnly, Invalid bool }

// The built-in sink can veto continuity across a native window or tab
// transition. No handle, process identifier or revision leaves the probe.
type windowSink interface {
	SubmitWindow(observe.Gate, observe.Sample, bool) bool
}

type Pipeline struct {
	Media      Reader[bool]
	Sites      Reader[native.Site]
	Check      func(string, string) Decision
	Current    func(native.Key) bool
	Fullscreen func(uintptr) bool
	Init       Apartment
}

const (
	siteBudget  = 300 * time.Millisecond
	frameBudget = 800 * time.Millisecond
)

// A fresh response channel for each request binds it to exactly one sample,
// even on a quick A-B-A switch. The next frame interrupts either wait.
func ask[T any](ctx context.Context, frames <-chan native.Frame, w worker[T], j native.Job, budget time.Duration) (value T, next *native.Frame) {
	deadline := j.At.Add(budget)
	if !time.Now().Before(deadline) {
		w.reset()
		return
	}
	query, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	result := make(chan T, 1)
	w.submit(request[T]{query, j, result})
	select {
	case <-query.Done():
	case <-j.Gate.Done:
	case f, open := <-frames:
		if open {
			next = &f
		}
	case v := <-result:
		if query.Err() == nil && time.Now().Before(deadline) && j.Current(j.Key) {
			return v, nil
		}
	}
	w.reset()
	return
}

func (p Pipeline) Run(ctx context.Context, frames <-chan native.Frame, sink observe.Sink) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	media := start(ctx, &wg, p.Init, p.Media)
	sites := start(ctx, &wg, p.Init, p.Sites)
	defer wg.Wait()
	// The pump can close frames while a provider ignores cancellation.
	// Finish the pending frame and every buffered submission first, then
	// cancel queries and signal the built-in sink before joining workers.
	if end, ok := sink.(interface{ EndObservations() }); ok {
		defer end.EndObservations()
	}
	defer cancel()
	var pending *native.Frame
	windows, hasWindows := sink.(windowSink)
	var previous native.Key
	var verified bool
	for ctx.Err() == nil {
		var f native.Frame
		if pending != nil {
			f = *pending
			pending = nil
		} else {
			select {
			case <-ctx.Done():
				return
			case frame, open := <-frames:
				if !open {
					return
				}
				f = frame
			}
		}
		select {
		case <-f.Gate.Done:
			continue
		default:
		}
		s := f.Sample
		prog := f.Target.Program
		current := false
		if f.Gate.Paused || s.Locked || s.Invalid || s.Sleeping || prog == nil {
			sites.reset()
			media.reset()
		} else {
			rule := p.Check(s.App, "")
			j := native.Job{Target: f.Target, At: s.At, Gate: f.Gate, Current: p.Current}
			if !rule.Invalid && !rule.Excluded && prog.Browser && prog.Site != nil {
				var site native.Site
				site, pending = ask(ctx, frames, sites, j, siteBudget)
				s.Mode = site.Mode
				if site.Mode == observe.Ordinary && site.Domain != "" {
					checked := p.Check(s.App, site.Domain)
					if !checked.Invalid {
						rule = checked
						s.Domain = site.Domain
					}
				}
			} else {
				sites.reset()
			}
			if pending == nil && !rule.Invalid && !rule.Excluded && !rule.InputOnly &&
				s.Mode != observe.Private && !(prog.Browser && rule.Restricted && s.Domain == "") &&
				len(prog.MediaIDs) > 0 {
				if p.Fullscreen != nil && p.Current(j.Key) {
					j.Fullscreen = p.Fullscreen(j.HWND)
				}
				s.Video, pending = ask(ctx, frames, media, j, frameBudget)
			} else {
				media.reset()
			}
			current = pending == nil && p.Current(j.Key)
			if !current {
				// A changed window can never inherit old results. Keep an already
				// established private stop even when the window disappears.
				s.Video = false
				s.Domain = ""
			}
		}
		if hasWindows {
			changed := !verified || !current || previous != f.Target.Key
			if !windows.SubmitWindow(f.Gate, s, changed) {
				return
			}
			previous, verified = f.Target.Key, current
		} else if !sink.Submit(f.Gate, s) {
			return
		}
	}
}
