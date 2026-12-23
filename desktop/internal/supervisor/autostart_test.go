package supervisor

import (
	"context"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
)

func TestAutostartReadbackAndCompensation(t *testing.T) {
	for _, mode := range []string{"success", "replace_failed", "write_failed", "rollback_failed", "silent_failure", "unknown", "drift"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeSettings(t, r.dir, false)
			d := r.deps()
			on := mode == "drift"
			changes := 0
			d.ReadAutostart = func() (bool, error) {
				if mode == "unknown" {
					return false, errSynthetic
				}
				return on, nil
			}
			d.Autostart = func(want bool) error {
				changes++
				if want {
					lr, err := d.Settings.Load()
					if err != nil || !lr.Settings.Autostart {
						t.Error("enabled before persisting explicit choice")
					}
				}
				if mode == "silent_failure" {
					return nil
				}
				if mode == "rollback_failed" && !want {
					return errSynthetic
				}
				on = want
				if want && (mode == "write_failed" || mode == "rollback_failed") {
					return errSynthetic
				}
				return nil
			}
			s := r.run(d)
			state := r.waitPhase(Recording)
			if changes != 0 || (state.AutostartState == "mismatch") != (mode == "drift") || (state.AutostartState == "unknown") != (mode == "unknown") {
				t.Fatal(state, changes)
			}
			v, _ := s.SettingsGet()
			path := d.Settings.Path
			if mode == "replace_failed" {
				d.Settings.Path = r.dir
			}
			want := mode != "drift"
			_, e := s.SettingsUpdate(v.Rev, Patch{Autostart: &want})
			d.Settings.Path = path
			v, _ = s.SettingsGet()
			lr, err := d.Settings.Load()
			if err != nil || lr.Settings.Autostart != v.Settings.Autostart {
				t.Fatal("stored preference disagrees with memory")
			}
			switch mode {
			case "success", "drift":
				if e != nil || on != want || v.Settings.Autostart != want || s.Status().AutostartState != "" {
					t.Fatal(e, on, s.Status())
				}
			default:
				if e == nil || e.Code != ipc.CodeStorage || v.Settings.Autostart {
					t.Fatal("failed silently", e, on)
				}
				if (mode == "replace_failed" || mode == "unknown") && changes != 0 {
					t.Fatal("enabled without a saved preference or a verifiable entry")
				}
				if on != (mode == "rollback_failed") {
					t.Fatal("unexpected registry value")
				}
				if (s.Status().AutostartState == "mismatch") != on || (s.Status().AutostartState == "unknown") != (mode == "unknown") {
					t.Fatal("missed drift", s.Status())
				}
			}
			s.Stop()
			if _, ok := r.waitResult(5 * time.Second); !ok {
				t.Fatal("shutdown timeout")
			}
		})
	}
}

func TestAutostartCompensationCannotEnableMissingEntry(t *testing.T) {
	for _, mode := range []string{"absent", "unknown", "changed_after_start"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeSettings(t, r.dir, false)
			d := r.deps()
			lr, err := d.Settings.Load()
			if err != nil {
				t.Fatal(err)
			}
			lr.Settings.Autostart = true
			if _, err := d.Settings.Save(lr.Settings); err != nil {
				t.Fatal(err)
			}
			on := mode == "changed_after_start"
			d.ReadAutostart = func() (bool, error) {
				if mode == "unknown" {
					return false, errSynthetic
				}
				return on, nil
			}
			d.Autostart = func(want bool) error {
				if want {
					on = true
					return nil
				}
				return errSynthetic
			}
			s := r.run(d)
			r.waitPhase(Recording)
			on = false
			v, _ := s.SettingsGet()
			off := false
			_, e := s.SettingsUpdate(v.Rev, Patch{Autostart: &off})
			s.Stop()
			if _, ok := r.waitResult(5 * time.Second); !ok {
				t.Fatal("shutdown timeout")
			}
			if on || e == nil || s.Status().AutostartState == "" {
				t.Errorf("failed disable created a login item or concealed drift: on=%v warning=%q", on, s.Status().AutostartState)
			}
		})
	}
}

func TestAutostartCanceledRepairRestoresOnlyOriginalEntry(t *testing.T) {
	for _, wasOn := range []bool{false, true} {
		r := newRig(t, "", nil)
		writeSettings(t, r.dir, true)
		d := r.deps()
		lr, err := d.Settings.Load()
		if err != nil {
			t.Fatal(err)
		}
		lr.Settings.Autostart = true
		if _, err := d.Settings.Save(lr.Settings); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		on, changes := wasOn, 0
		d.ReadAutostart = func() (bool, error) { return on, nil }
		d.Autostart = func(want bool) error {
			on = want
			changes++
			cancel()
			return nil
		}
		s := r.run(d)
		r.waitPhase(Paused)
		v, _ := s.SettingsGet()
		want := !wasOn
		_, e := s.Control(context.Background(), ctx).SettingsUpdate(v.Rev, Patch{Autostart: &want})
		cancel()
		s.Stop()
		if _, ok := r.waitResult(5 * time.Second); !ok {
			t.Fatal("shutdown timeout")
		}
		lr, err = d.Settings.Load()
		if err != nil || !lr.Settings.Autostart || on != wasOn || changes != 2 || e == nil ||
			(s.Status().AutostartState == "mismatch") != !wasOn {
			t.Errorf("inconsistent rollback: wasOn=%v on=%v changes=%d warning=%q", wasOn, on, changes, s.Status().AutostartState)
		}
	}
}
