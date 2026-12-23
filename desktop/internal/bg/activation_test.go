package bg

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/supervisor"
)

// Queue an activation while step 4 is still creating the listeners. It can
// only reach Native after the tray object and its callbacks are published.
func TestEarlyActivationNativeFallback(t *testing.T) {
	type reply struct {
		action string
		err    error
	}
	result := make(chan reply, 1)
	w := launch(t, t.TempDir(), false, func(o *Options, w *world) {
		o.WebView2 = func() bool { return false }
		o.Listen = func(kind string) (ipc.Listener, error) {
			if kind == ipc.PipeUI {
				return w.ui, nil
			}
			waiting := make(chan struct{})
			go func() {
				close(waiting)
				conn, err := w.ctl.Dial()
				if err != nil {
					result <- reply{err: err}
					return
				}
				c, err := ipc.Dial(conn, ipc.RoleActivate, "test", 16<<20, nil)
				if err != nil {
					result <- reply{err: err}
					return
				}
				defer c.Close()
				raw, e := c.Call(context.Background(), "ui.show", nil)
				if e != nil {
					result <- reply{err: e}
					return
				}
				var out struct{ Action string }
				err = json.Unmarshal(raw, &out)
				result <- reply{out.Action, err}
			}()
			<-waiting
			return w.ctl, nil
		}
	})
	h := <-w.host
	defer func() { h.Sup.Stop(); <-w.code }()
	select {
	case got := <-result:
		if got.err != nil || got.action != "native" {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("early activation did not complete")
	}
	waitPhase(t, h, supervisor.ConsentNeeded)
	if len(w.spawns) != 0 || h.Sup.Status().Consent {
		t.Fatal("missing WebView2 activated capture or window")
	}
}

type failedListener struct{}

func (failedListener) Accept() (ipc.Conn, error) {
	return nil, errors.New("unreported endpoint detail")
}
func (failedListener) Close() error { return nil }

func TestServeFailureIsVisible(t *testing.T) {
	w := launch(t, t.TempDir(), false, func(o *Options, w *world) {
		o.Listen = func(kind string) (ipc.Listener, error) {
			if kind == ipc.PipeUI {
				return w.ui, nil
			}
			return failedListener{}, nil
		}
	})
	h := <-w.host
	defer func() { h.Sup.Stop(); <-w.code }()
	for range 500 {
		if h.Sup.Status().IPC == "failed" {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("unexpected listener exit was hidden")
}

func TestNoTrayKeepsFirstConsentAndNativeExitReachable(t *testing.T) {
	w := launch(t, t.TempDir(), false)
	h := <-w.host
	defer func() { h.Sup.Stop(); <-w.code }()
	waitPhase(t, h, supervisor.ConsentNeeded)
	h.Sup.SetAux(func(s *supervisor.Status) { s.Tray = "unavailable" })
	ctl := w.dial(ipc.RoleActivate)
	defer ctl.Close()
	var first, second struct{ Action string }
	call(t, ctl, "ui.show", nil, &first)
	if first.Action != "started" {
		t.Fatal("first consent not reachable", first)
	}
	p := <-w.spawns
	h.UI.Ready(p.PID())
	call(t, ctl, "ui.show", nil, &second)
	if second.Action != "native" || len(w.spawns) > 0 {
		t.Fatal("missing native fallback", second)
	}
	if h.UI.Open() != "focused" {
		t.Fatal("native open cannot focus original window")
	}
	p.exit <- 0
}
