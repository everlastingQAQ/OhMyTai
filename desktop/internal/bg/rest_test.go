package bg

import (
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
)

// Memory is handed back after the start, after the Store was opened, and
// when the window has gone; the program is idle only without one.
func TestMemoryIsHandedBackWhenTheWorkIsOver(t *testing.T) {
	rests := make(chan bool, 64)
	w := launch(t, t.TempDir(), true, func(o *Options, _ *world) {
		o.Rest, o.RestAfter = func(idle bool) { rests <- idle }, 50*time.Millisecond
	})
	h := <-w.host
	defer func() { h.Sup.Stop(); <-w.code }()
	next := func(when string, idle bool) {
		t.Helper()
		select {
		case got := <-rests:
			if got != idle {
				t.Fatalf("%s: idle %v", when, got)
			}
		case <-time.After(5 * time.Second):
			t.Fatal(when)
		}
		// Once is enough.
		select {
		case <-rests:
			t.Fatal(when, "again")
		case <-time.After(150 * time.Millisecond):
		}
	}
	waitPhase(t, h, supervisor.ConsentNeeded)
	next("after the start", true)
	window := <-w.spawns
	ui := w.dial(ipc.RoleUI)
	st := waitPhase(t, h, supervisor.ConsentNeeded)
	call(t, ui, "consent.grant", map[string]any{"statusRev": st.StatusRev, "textVersion": settings.ConsentTextVersion}, nil)
	waitPhase(t, h, supervisor.Recording)
	next("after the Store was opened", false)
	ui.Close()
	window.exit <- 0
	next("after the window has gone", true)
}

func TestIdleWorkingSetThresholdTrim(t *testing.T) {
	const threshold = 15 << 20
	var ws atomic.Uint64
	var wsOK atomic.Bool
	wsOK.Store(true)
	ws.Store(10 << 20) // below threshold initially

	rests := make(chan bool, 64)
	w := launch(t, t.TempDir(), false, func(o *Options, _ *world) {
		o.Rest = func(idle bool) { rests <- idle }
		o.RestAfter = 10 * time.Second // keep burst timer out of the way
		o.IdleRestInterval = 30 * time.Millisecond
		o.IdleRestThreshold = threshold
		o.WorkingSet = func() (uint64, bool) { return ws.Load(), wsOK.Load() }
	})
	h := <-w.host
	waitPhase(t, h, supervisor.ConsentNeeded)

	// 1. Below threshold while idle -> no trim.
	select {
	case v := <-rests:
		t.Fatalf("trimmed below threshold: idle=%v", v)
	case <-time.After(120 * time.Millisecond):
	}

	// 2. Measurement failure -> no trim.
	wsOK.Store(false)
	ws.Store(25 << 20)
	select {
	case v := <-rests:
		t.Fatalf("trimmed on measurement failure: idle=%v", v)
	case <-time.After(120 * time.Millisecond):
	}

	// 3. Above threshold while a UI window is connected -> no trim.
	h.UI.Show()
	window := <-w.spawns
	ui := w.dial(ipc.RoleUI)
	for range 100 {
		if h.API.Windows() == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	wsOK.Store(true)
	ws.Store(25 << 20)
	select {
	case v := <-rests:
		t.Fatalf("trimmed while UI connected: idle=%v", v)
	case <-time.After(120 * time.Millisecond):
	}

	// 4. Disconnect UI window -> now idle + above threshold -> trims with idle=true.
	ui.Close()
	window.exit <- 0
	select {
	case got := <-rests:
		if !got {
			t.Fatal("expected idle=true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("did not trim after window closed while above threshold")
	}

	// 5. Stop cleanly stops the ticker goroutine and burst timer.
	h.Sup.Stop()
	select {
	case code := <-w.code:
		if code != 0 {
			t.Fatalf("exit code %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bg.Run did not exit")
	}
	// Drain any buffered signal from right before stop, then ensure no more arrive.
	for len(rests) > 0 {
		<-rests
	}
	time.Sleep(100 * time.Millisecond)
	if len(rests) != 0 {
		t.Fatal("idle trim kept firing after bg.Run returned")
	}
}
