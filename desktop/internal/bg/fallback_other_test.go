//go:build !windows

package bg

import (
	"testing"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/tray"
)

// When both normal entry points fail, the native controls must surface
// once and remain reachable. A recovered tray can restore normal dismissal.
func TestCombinedActivationFailure(t *testing.T) {
	w := launch(t, t.TempDir(), false, func(o *Options, w *world) {
		o.Listen = func(kind string) (ipc.Listener, error) {
			if kind == ipc.PipeCtl {
				return nil, ipc.ErrSquatted
			}
			return w.ui, nil
		}
	})
	h := <-w.host
	defer func() { h.Sup.Stop(); <-w.code }()
	st := waitPhase(t, h, supervisor.ConsentNeeded)
	if st.IPC != "squatted" || h.Tray.StatusShows() != 0 {
		t.Fatal(st)
	}
	set := func(state string) { h.Sup.SetAux(func(x *supervisor.Status) { x.Tray = state }) }
	set("retrying")
	set("unavailable")
	v := h.Tray.Last()
	if h.Tray.StatusShows() != 1 || !v.KeepStatus || !v.IPCFailed || v.UIDown {
		t.Fatal(v, h.Tray.StatusShows())
	}
	var confirmedExit, minimize bool
	for _, it := range tray.StatusButtons(v, false) {
		if it.ID == tray.CmdExit && it.Enabled {
			confirmedExit = true
		}
		if it.ID == tray.CmdClose && it.Text == "最小化" {
			minimize = true
		}
	}
	if !confirmedExit || !minimize {
		t.Fatal("lost exit control", v)
	}
	set("ok")
	if h.Tray.Last().KeepStatus {
		t.Fatal("still minimized on dismiss")
	}
	set("unavailable")
	if h.Tray.StatusShows() != 2 {
		t.Fatal("native controls not restored")
	}
}

func TestSquattedUIPipeNeverLaunchesWindow(t *testing.T) {
	w := launch(t, t.TempDir(), false, func(o *Options, w *world) {
		o.Listen = func(kind string) (ipc.Listener, error) {
			if kind == ipc.PipeUI {
				return nil, ipc.ErrSquatted
			}
			return w.ctl, nil
		}
	})
	h := <-w.host
	defer func() { h.Sup.Stop(); <-w.code }()
	waitPhase(t, h, supervisor.ConsentNeeded)
	ctl := w.dial(ipc.RoleActivate)
	defer ctl.Close()
	var a struct{ Action string }
	call(t, ctl, "ui.show", nil, &a)
	if a.Action != "native" || !h.Tray.Last().UIDown || h.Tray.StatusShows() != 1 || len(w.spawns) > 0 {
		t.Fatal(a, h.Tray.Last())
	}
	for _, it := range tray.StatusButtons(h.Tray.Last(), false) {
		if it.ID == tray.CmdOpen {
			t.Fatal("unsafe UI launch still offered")
		}
	}
}
