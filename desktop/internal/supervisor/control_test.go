package supervisor

import (
	"context"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
)

func TestRevocationDuringGrant(t *testing.T) {
	for _, stage := range []string{"open", "start", "request", "stop"} {
		t.Run(stage, func(t *testing.T) {
			r := newRig(t, "", nil)
			d := r.deps()
			entered, release := make(chan struct{}), make(chan struct{})
			block := func() { close(entered); <-release }
			r.open = func(path string, rules activity.Rules) (*activity.Store, error) {
				if stage != "start" {
					block()
				}
				return activity.Open(path, rules)
			}
			r.start = func(ctx context.Context, store *activity.Store, cfg collector.Config) (*collector.Session, error) {
				if !cfg.Paused {
					t.Error("started unpaused before final authorization")
				}
				block()
				return collector.StartSource(ctx, store, r.feed, cfg.Paused)
			}
			s := r.run(d)
			r.waitPhase(ConsentNeeded)
			v, _ := s.SettingsGet()
			apps := []AppPatch{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
			if _, e := s.SettingsUpdate(v.Rev, Patch{Apps: &apps}); e != nil {
				t.Fatal(e)
			}
			req, cancel := context.WithCancel(context.Background())
			defer cancel()
			conn, disconnect := context.WithCancel(context.Background())
			defer disconnect()
			result := make(chan *ipc.Error, 1)
			go func() {
				_, e := s.Control(req, conn).ConsentGrant(s.Status().StatusRev, settings.ConsentTextVersion)
				result <- e
			}()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("grant did not open")
			}
			lr, err := d.Settings.Load()
			if err != nil || !lr.Settings.Consent.Granted || !d.State.MarkerPresent() {
				t.Fatal("grant must be saved with a marker before Open")
			}
			switch stage {
			case "request":
				cancel()
			case "stop":
				s.Stop()
			default:
				disconnect()
			}
			close(release)
			if e := <-result; e == nil {
				t.Error("revoked grant succeeded")
			}
			if stage != "stop" {
				st := r.waitPhase(ConsentNeeded, Recording, Paused)
				if st.Phase != ConsentNeeded || !st.Paused || st.Consent {
					t.Fatal(st)
				}
			}
			s.Stop()
			if _, ok := r.waitResult(5 * time.Second); !ok {
				t.Fatal("shutdown timeout")
			}
			lr, err = d.Settings.Load()
			if err != nil || lr.Settings.Consent.Granted || !lr.Settings.Paused || (stage != "start" && r.starts.Load() != 0) {
				t.Fatal(lr, err)
			}
			for _, st := range r.stats {
				if st.Phase == Recording {
					t.Fatal("transient admission")
				}
			}
		})
	}
}

// Simulate an independent disconnect precisely at the first post-replace
// liveness check. Both replaces below go through the real atomic Store.
type disconnectOnSave struct {
	context.Context
	disconnect context.CancelFunc
	store      *settings.Store
	rev        uint64
}

func (d disconnectOnSave) Err() error {
	if lr, err := d.store.Load(); err == nil && lr.Settings.Rev > d.rev {
		d.disconnect()
	}
	return d.Context.Err()
}
func TestRevocationAfterReplacingPreferences(t *testing.T) {
	for _, what := range []string{"resume", "catalog", "autostart"} {
		t.Run(what, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeSettings(t, r.dir, true)
			d := r.deps()
			d.Autostart = func(bool) error { t.Error("mutated login item after disconnect"); return nil }
			s := r.run(d)
			st := r.waitPhase(Paused)
			v, _ := s.SettingsGet()
			conn, detach := context.WithCancel(context.Background())
			defer detach()
			ctl := s.Control(context.Background(), disconnectOnSave{conn, detach, d.Settings, v.Rev})
			var err *ipc.Error
			switch what {
			case "resume":
				_, err = ctl.SetPaused(false, st.CaptureRev)
			case "catalog":
				apps := []AppPatch{{Exe: "chat.exe", Name: "Chat", Category: "Other"}}
				_, err = ctl.SettingsUpdate(v.Rev, Patch{Apps: &apps})
			case "autostart":
				on := true
				_, err = ctl.SettingsUpdate(v.Rev, Patch{Autostart: &on})
			}
			if err == nil {
				t.Error("revoked update succeeded")
			}
			// A subsequent loop command is a barrier for rollback completion.
			if _, err = s.SetPaused(true, st.CaptureRev); err != nil {
				t.Fatal(err)
			}
			next, e := d.Settings.Load()
			if e != nil || next.Settings.Rev <= v.Rev || !next.Settings.Paused || next.Settings.Autostart || next.Settings.Apps[0].Exe != "editor.exe" {
				t.Fatal(next, e)
			}
			if st = s.Status(); st.Phase != Paused || !st.Paused || st.CaptureRev != 0 {
				t.Fatal(st)
			}
			if r.opens.Load() != 1 {
				t.Error("reopened with stale catalog")
			}
			s.Stop()
			if _, ok := r.waitResult(5 * time.Second); !ok {
				t.Fatal("shutdown timeout")
			}
		})
	}
}

func TestCanceledCommandNeverExecutesFromQueue(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	s := r.run(r.deps())
	st := r.waitPhase(Paused)
	entered, release := make(chan struct{}), make(chan struct{})
	s.post(event{kind: "cmd", cmd: func() { close(entered); <-release }})
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan *ipc.Error, 1)
	go func() { _, err := s.Control(ctx, context.Background()).SetPaused(false, st.CaptureRev); result <- err }()
	for deadline := time.Now().Add(5 * time.Second); len(s.events) == 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if len(s.events) == 0 {
		t.Fatal("command not queued")
	}
	cancel()
	if e := <-result; e == nil {
		t.Error("canceled command reported success")
	}
	close(release)
	p, e := s.SetPaused(true, st.CaptureRev)
	if e != nil || p.CaptureRev != st.CaptureRev {
		t.Fatal("applied canceled resume", p, e)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}
