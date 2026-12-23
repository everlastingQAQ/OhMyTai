package probe

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

type fake[T any] func(context.Context, native.Job) T

func (f fake[T]) Read(ctx context.Context, j native.Job) T { return f(ctx, j) }
func (fake[T]) Reset()                                     {}

type output chan observe.Sample

func (o output) Gate() observe.Gate { return observe.Gate{} }
func (o output) Submit(g observe.Gate, s observe.Sample) bool {
	select {
	case <-g.Done:
		return true
	default:
	}
	o <- s
	return true
}

func frame(id uint64, gate chan struct{}) native.Frame {
	return native.Frame{Gate: observe.Gate{Done: gate},
		Sample: observe.Sample{At: time.Now(), App: "Chrome", Browser: true},
		Target: native.Target{Key: native.Key{Revision: id},
			Program: &native.Program{Browser: true, Site: &native.Profile{}, MediaIDs: []string{"Chrome"}}}}
}

func pipeline() Pipeline {
	return Pipeline{
		Current: func(native.Key) bool { return true },
		Init:    func() func() { return func() {} },
		Check:   func(string, string) Decision { return Decision{} },
		Sites: fake[native.Site](func(context.Context, native.Job) native.Site {
			return native.Site{Mode: observe.Ordinary, Domain: "learn.example"}
		}),
		Media: fake[bool](func(context.Context, native.Job) bool { return true }),
	}
}

func receive[T any](t *testing.T, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("pipeline stalled")
	}
	var zero T
	return zero
}

func launch(t *testing.T, p Pipeline) (chan native.Frame, output, context.CancelFunc) {
	t.Helper()
	in := make(chan native.Frame, 4)
	out := make(output, 8)
	done := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	go func() { defer close(done); p.Run(ctx, in, out) }()
	finish := func() { cancel(); receive(t, done) }
	t.Cleanup(finish)
	return in, out, finish
}

func TestStaleWindowAndLateCompletion(t *testing.T) {
	for _, pause := range []bool{false, true} {
		p := pipeline()
		began, release := make(chan struct{}), make(chan struct{})
		p.Sites = fake[native.Site](func(_ context.Context, j native.Job) native.Site {
			if j.Revision == 1 {
				close(began)
				<-release // simulate a provider returning after cancellation
				return native.Site{Mode: observe.Ordinary, Domain: "stale.example"}
			}
			return native.Site{Mode: observe.Ordinary, Domain: "current.example"}
		})
		in, out, _ := launch(t, p)
		g := make(chan struct{})
		in <- frame(1, g)
		receive(t, began)
		if pause {
			close(g)
		}
		f := frame(2, make(chan struct{}))
		f.Gate.Paused = pause
		f.Target.Program = nil
		in <- f
		if !pause {
			if s := receive(t, out); s.Video || s.Domain != "" {
				t.Fatal("carried foreground across change")
			}
		}
		if s := receive(t, out); s.Domain != "" || s.Video {
			t.Fatal("stale attribution")
		}
		close(release)
		in <- frame(3, make(chan struct{}))
		if s := receive(t, out); s.Domain != "current.example" || !s.Video {
			t.Fatal("new query lost")
		}
	}
}

func TestTimeoutDoesNotBlockVideo(t *testing.T) {
	p := pipeline()
	p.Sites = fake[native.Site](func(ctx context.Context, _ native.Job) native.Site {
		<-ctx.Done()
		return native.Site{Mode: observe.Ordinary, Domain: "late.example"}
	})
	in, out, _ := launch(t, p)
	in <- frame(1, make(chan struct{}))
	if s := receive(t, out); s.Domain != "" || !s.Video {
		t.Fatal("video depended on a slow site")
	}
}
func TestPolicyBeforeQueries(t *testing.T) {
	for _, tc := range []struct {
		app, site    Decision
		mode         observe.Mode
		domain       string
		sites, media int32
	}{
		{app: Decision{Excluded: true}},
		{app: Decision{Invalid: true}},
		{mode: observe.Private, sites: 1},
		{mode: observe.Unverified, app: Decision{Restricted: true}, sites: 1},
		{mode: observe.Ordinary, domain: "blocked.example", site: Decision{Excluded: true}, sites: 1},
		{mode: observe.Ordinary, domain: "ai.example", site: Decision{InputOnly: true}, sites: 1},
		{mode: observe.Unverified, sites: 1, media: 1},
	} {
		var siteCalls, mediaCalls atomic.Int32
		p := pipeline()
		p.Check = func(app, domain string) Decision {
			if domain == "" {
				return tc.app
			}
			return tc.site
		}
		p.Sites = fake[native.Site](func(context.Context, native.Job) native.Site {
			siteCalls.Add(1)
			return native.Site{Mode: tc.mode, Domain: tc.domain}
		})
		p.Media = fake[bool](func(context.Context, native.Job) bool { mediaCalls.Add(1); return true })
		in, out, stop := launch(t, p)
		in <- frame(1, make(chan struct{}))
		receive(t, out)
		stop()
		if siteCalls.Load() != tc.sites || mediaCalls.Load() != tc.media {
			t.Fatal("unexpected provider access")
		}
	}
}
func TestMediaCancellationAndNoSiteDependency(t *testing.T) {
	var alive atomic.Int32
	p := pipeline()
	p.Init = func() func() { alive.Add(1); return func() { alive.Add(-1) } }
	began := make(chan struct{})
	p.Media = fake[bool](func(ctx context.Context, j native.Job) bool {
		if j.Revision == 1 {
			close(began)
			<-ctx.Done()
		}
		return true
	})
	in, out, stop := launch(t, p)
	f := frame(1, make(chan struct{}))
	f.Target.Program.Site = nil
	in <- f
	receive(t, began)
	f = frame(2, make(chan struct{}))
	f.Target.Program.Site = nil
	in <- f
	if s := receive(t, out); s.Video || s.Domain != "" {
		t.Fatal("late media accepted")
	}
	if s := receive(t, out); !s.Video || s.Domain != "" {
		t.Fatal("no video when sites off")
	}
	stop()
	if alive.Load() != 0 {
		t.Fatal("unbalanced apartments")
	}
}
