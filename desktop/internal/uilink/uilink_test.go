package uilink

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
)

type echo struct{ calls atomic.Int32 }

func (h *echo) Call(_ context.Context, _ *ipc.ServerConn, m string, p json.RawMessage) (any, *ipc.Error) {
	h.calls.Add(1)
	return map[string]string{"m": m}, nil
}

type world struct {
	l     *ipc.MemListener
	srv   *ipc.Server
	conns chan *ipc.ServerConn
	mu    sync.Mutex
	infos []ConnInfo
	evs   []Event
	bg    atomic.Bool
}

func newWorld(t *testing.T, build string) (*world, *Link) {
	w := &world{l: ipc.NewMemListener(), conns: make(chan *ipc.ServerConn, 8)}
	w.srv = &ipc.Server{Kind: ipc.PipeUI, Build: build, Epoch: "e", Limits: ipc.UILimits(), Handler: &echo{},
		Attach: func(c *ipc.ServerConn) { w.conns <- c }}
	go w.srv.Serve(w.l)
	link := New(Deps{
		Build:    "b",
		Dial:     func(time.Duration) (ipc.Conn, error) { return w.l.Dial() },
		BgExists: func() bool { return w.bg.Load() },
		OnEvent:  func(e Event) { w.mu.Lock(); w.evs = append(w.evs, e); w.mu.Unlock() },
		OnConn:   func(i ConnInfo) { w.mu.Lock(); w.infos = append(w.infos, i); w.mu.Unlock() },
		Backoff:  []time.Duration{10 * time.Millisecond, 20 * time.Millisecond},
	})
	t.Cleanup(func() { link.Close(); w.l.Close() })
	return w, link
}

func (w *world) last() ConnInfo {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.infos) == 0 {
		return ConnInfo{}
	}
	return w.infos[len(w.infos)-1]
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	for range 400 {
		if f() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

func TestAllowListAndCalls(t *testing.T) {
	_, l := newWorld(t, "b")
	if err := l.Start(time.Second); err != nil {
		t.Fatal(err)
	}
	if _, e := l.Call(context.Background(), "ui.status", nil); e == nil || e.Code != ipc.CodeBadRequest {
		t.Fatal("ui.status must stay internal", e)
	}
	if _, e := l.Call(context.Background(), "ui.show", nil); e == nil {
		t.Fatal("activate-only method reached the pipe")
	}
	r, e := l.Call(context.Background(), "status.get", nil)
	if e != nil || string(r) != `{"m":"status.get"}` {
		t.Fatal(string(r), e)
	}
}

// T-F5 (link side): a drop shows disconnected at once, reconnects by
// itself, never starts the background, and offers start only when the
// election mutex is gone.
func TestReconnect(t *testing.T) {
	w, l := newWorld(t, "b")
	if err := l.Start(time.Second); err != nil {
		t.Fatal(err)
	}
	c := <-w.conns
	w.bg.Store(true)
	c.Close()
	waitFor(t, func() bool { return w.last().State == Connected && w.last().Generation == 2 })
	w.mu.Lock()
	sawDown := false
	for _, i := range w.infos {
		if i.State == Disconnected {
			sawDown = true
			if i.CanStart {
				t.Error("canStart while the mutex exists")
			}
		}
	}
	w.mu.Unlock()
	if !sawDown {
		t.Fatal("no disconnected state")
	}
	if r, e := l.Call(context.Background(), "zone.get", nil); e != nil || len(r) == 0 {
		t.Fatal(e)
	}
}

func TestCanStartAfterTenSeconds(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	l := New(Deps{Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now }, BgExists: func() bool { return false }})
	if l.Info().CanStart {
		t.Fatal("too early")
	}
	mu.Lock()
	now = now.Add(11 * time.Second)
	mu.Unlock()
	if !l.Info().CanStart {
		t.Fatal("start offered after 10 s with no background")
	}
}

func TestMismatch(t *testing.T) {
	_, l := newWorld(t, "other")
	err := l.Start(time.Second)
	var bye *ipc.ErrBye
	if err == nil || !asBye(err, &bye) || bye.Code != "build_mismatch" {
		t.Fatal(err)
	}
}

func asBye(err error, out **ipc.ErrBye) bool {
	b, ok := err.(*ipc.ErrBye)
	*out = b
	return ok
}

func TestSessionBoundCallsEventsAndRetries(t *testing.T) {
	w, l := newWorld(t, "b")
	if err := l.Start(time.Second); err != nil {
		t.Fatal(err)
	}
	old := l.Info()
	l.mu.Lock()
	first := l.c
	l.mu.Unlock()
	if old.Generation != 1 || old.Epoch != "e" {
		t.Fatal(old)
	}
	for range 10 {
		l.Retry()
	}
	time.Sleep(40 * time.Millisecond)
	if l.Info().Ref != old.Ref || l.Info().State != Connected {
		t.Fatal("retry retired healthy pipe")
	}

	(<-w.conns).Close()
	waitFor(t, func() bool { return l.Info().Generation == 2 })
	c := <-w.conns
	cur := l.Info().Ref
	l.event(first, ipc.Event{N: "app.exiting"})
	if l.Info().State != Connected {
		t.Fatal("late exit escaped")
	}
	for _, ref := range []Ref{old.Ref, {}, {Generation: cur.Generation, Epoch: "wrong"}} {
		for _, m := range []string{"consent.grant", "capture.setPaused", "ui.ready", "settings.update"} {
			if _, e := l.CallFor(context.Background(), m, nil, ref); e == nil || e.Code != ipc.CodeDisconnected {
				t.Fatal(m, e)
			}
		}
	}
	if w.srv.Handler.(*echo).calls.Load() != 0 {
		t.Fatal("stale calls reached new host")
	}
	if _, e := l.CallFor(context.Background(), "status.get", nil, cur); e != nil {
		t.Fatal(e)
	}
	c.PushFocus(1)
	waitFor(t, func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return len(w.evs) == 1 && w.evs[0].Ref == cur && w.evs[0].N == "ui.focus"
	})
	c.PushExiting()
	waitFor(t, func() bool { return l.Info().State == Exiting })
	c.Close()
	time.Sleep(50 * time.Millisecond)
	if l.Info().State != Exiting || l.Info().Ref != cur {
		t.Fatal("should not reconnect after app.exiting")
	}
}

func TestCloseDuringReconnect(t *testing.T) {
	w, l := newWorld(t, "b")
	dial := l.d.Dial
	in, release := make(chan struct{}), make(chan struct{})
	var n atomic.Int32
	l.d.Dial = func(d time.Duration) (ipc.Conn, error) {
		if n.Add(1) == 2 {
			close(in)
			<-release
		}
		return dial(d)
	}
	if err := l.Start(time.Second); err != nil {
		t.Fatal(err)
	}
	(<-w.conns).Close()
	select {
	case <-in:
	case <-time.After(time.Second):
		t.Fatal("did not reconnect")
	}
	l.Retry()
	l.Close()
	close(release)
	select {
	case c := <-w.conns:
		select {
		case <-c.Context().Done():
		case <-time.After(time.Second):
			t.Fatal("leaked handshake")
		}
	case <-time.After(time.Second):
		t.Fatal("handshake never finished")
	}
	if l.Info().State == Connected || l.Info().Generation != 1 {
		t.Fatal("closed window reconnected")
	}
}

func TestExitReceiptClosesOnlyTheCurrentLink(t *testing.T) {
	w, l := newWorld(t, "b")
	if err := l.Start(time.Second); err != nil {
		t.Fatal(err)
	}
	c := <-w.conns
	c.PushExiting()
	select {
	case <-c.Context().Done():
	case <-time.After(500 * time.Millisecond):
		t.Fatal("no peer EOF after exit delivery")
	}
	if l.Info().State != Exiting {
		t.Fatal("lost terminal state")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.evs) != 1 || w.evs[0].N != "app.exiting" {
		t.Fatal("acknowledged before delivering the exit event")
	}
}

// The page cannot name a file: only the window's own dialog gives the path of a
// data job, and the job goes over the connection the dialog was opened for.
func TestPickedFiles(t *testing.T) {
	w, l := newWorld(t, "b")
	if err := l.Start(time.Second); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, m := range []string{"data.backup", "data.export", "data.inspect"} {
		if _, e := l.Call(ctx, m, json.RawMessage(`{"path":"/x"}`)); e == nil || e.Code != ipc.CodeBadRequest {
			t.Fatal(m, "from the page:", e)
		}
	}
	asked := 0
	pick := func(path string) func() string { return func() string { asked++; return path } }
	ref := l.Info().Ref
	for _, m := range []string{"status.get", "data.restore"} {
		if _, e := l.Picked(ctx, m, nil, ref, pick("/x")); e == nil || e.Code != ipc.CodeBadRequest || asked != 0 {
			t.Fatal(m, e, asked)
		}
	}
	if r, e := l.Picked(ctx, "data.backup", nil, ref, pick("")); r != nil || e != nil || asked != 1 {
		t.Fatal("nothing picked:", string(r), e, asked)
	}
	if r, e := l.Picked(ctx, "data.backup", nil, ref, pick("/x")); e != nil || string(r) != `{"m":"data.backup"}` {
		t.Fatal(string(r), e)
	}
	old := ref
	(<-w.conns).Close()
	waitFor(t, func() bool { return w.last().State == Connected && w.last().Generation == 2 })
	if _, e := l.Picked(ctx, "data.export", nil, old, pick("/x")); e == nil || asked != 2 {
		t.Fatal("a dialog for a connection that is gone:", e, asked)
	}
	// Replaced while the dialog was open.
	<-w.conns
	_, e := l.Picked(ctx, "data.export", nil, l.Info().Ref, func() string {
		last := l.Info().Generation
		l.mu.Lock()
		c := l.c
		l.mu.Unlock()
		c.Close()
		waitFor(t, func() bool { return l.Info().Generation > last && l.Info().State == Connected })
		return "/x"
	})
	if e == nil || e.Code != ipc.CodeDisconnected {
		t.Fatal(e)
	}
}
