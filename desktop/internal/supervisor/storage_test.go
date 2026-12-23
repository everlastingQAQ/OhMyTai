package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
)

func expectSettingsUnavailable(t *testing.T, s *Supervisor, phase string) {
	t.Helper()
	if _, e := s.SettingsGet(); e == nil || e.Code != ipc.CodeUnavailable || e.Extra["phase"] != phase || e.Retry {
		t.Fatalf("settings.get without a current snapshot in %s: %+v", phase, e)
	}
}

func TestCheckStorageUnderLockAndOnReopen(t *testing.T) {
	for _, retry := range []bool{false, true} {
		r := newRig(t, "", nil)
		writeSettings(t, r.dir, false)
		d := r.deps()
		var checks atomic.Int32
		d.CheckStorage = func() error {
			r.lock.mu.Lock()
			held := r.lock.held
			r.lock.mu.Unlock()
			if !held {
				t.Error("checked outside library lock")
			}
			switch checks.Add(1) {
			case 1, 4:
				return errSynthetic
			}
			return nil
		}
		s := r.run(d)
		st := r.waitPhase(StorageError)
		if st.Code != "datadir" || d.State.MarkerPresent() || st.Apps != 0 || st.Consent || r.opens.Load() != 0 {
			t.Fatal(st)
		}
		expectSettingsUnavailable(t, s, StorageError)
		if _, e := s.Retry(st.StatusRev); e != nil {
			t.Fatal(e)
		}
		r.waitPhase(Recording)
		v, _ := s.SettingsGet()
		apps := []AppPatch{{Exe: "editor.exe", Name: "Editor", Category: "Study"}}
		if _, e := s.SettingsUpdate(v.Rev, Patch{Apps: &apps}); e != nil {
			t.Fatal(e)
		}
		st = r.waitPhase(StorageError)
		if st.Code != "datadir" || checks.Load() != 4 || r.opens.Load() != 1 || r.starts.Load() != 1 {
			t.Fatal(st, checks.Load(), r.opens.Load())
		}
		// The same error after a committed update still has current settings.
		got, e := s.SettingsGet()
		if e != nil || got.Rev != v.Rev+1 || got.Settings.Rev != got.Rev || len(got.Settings.Apps) != 1 ||
			got.Settings.Apps[0].Category != "Study" || got.Settings.Consent.At != "" {
			t.Fatal("lost the published settings on reopen", e)
		}
		if retry {
			if _, e := s.Retry(st.StatusRev); e != nil {
				t.Fatal(e)
			}
			r.waitPhase(Recording)
			if checks.Load() != 5 || r.opens.Load() != 2 {
				t.Fatal(checks.Load(), r.opens.Load())
			}
		}
		s.Stop()
		if _, ok := r.waitResult(5 * time.Second); !ok || r.lock.rels.Load() != 1 || d.State.MarkerPresent() == retry {
			t.Fatal("handover or marker", retry)
		}
		expectSettingsUnavailable(t, s, Stopping)
	}
}

func TestRevokedGrantDuringFailedRecheck(t *testing.T) {
	r := newRig(t, "", nil)
	d := r.deps()
	blocked, release := make(chan struct{}), make(chan struct{})
	var calls int
	d.CheckStorage = func() error {
		calls++
		if calls == 2 {
			close(blocked)
			<-release
		}
		if calls == 2 || calls == 3 {
			return errSynthetic
		}
		return nil
	}
	s := r.run(d)
	r.waitPhase(ConsentNeeded)
	v, _ := s.SettingsGet()
	apps := []AppPatch{{Exe: "editor.exe", Name: "Editor", Category: "Other"}}
	if _, e := s.SettingsUpdate(v.Rev, Patch{Apps: &apps}); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		_, e := s.Control(ctx, context.Background()).ConsentGrant(s.Status().StatusRev, settings.ConsentTextVersion)
		done <- e != nil
	}()
	select {
	case <-blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("CheckStorage not reached")
	}
	cancel()
	close(release)
	st := r.waitPhase(StorageError)
	if !<-done || st.Code != "datadir" || st.Consent || st.Settings != "unsaved" || r.opens.Load() != 0 {
		t.Fatal(st)
	}
	if _, e := s.Retry(st.StatusRev); e != nil {
		t.Fatal(e)
	}
	// A failed full reload must not expose the previous in-memory copy.
	st = r.waitPhase(StorageError)
	if st.Code != "datadir" {
		t.Fatal(st)
	}
	expectSettingsUnavailable(t, s, StorageError)
	if _, e := s.Retry(st.StatusRev); e != nil {
		t.Fatal(e)
	}
	r.waitPhase(ConsentNeeded)
	got, e := s.SettingsGet()
	if e != nil || got.Rev <= v.Rev || got.Settings.Consent.Granted || !got.Settings.Paused || len(got.Settings.Apps) != 1 {
		t.Fatal("wrong settings after recovery", e)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok || r.opens.Load() != 0 || r.starts.Load() != 0 {
		t.Fatal("stale grant revived")
	}
	lr, err := d.Settings.Load()
	if err != nil || lr.Settings.Consent.Granted || !lr.Settings.Paused {
		t.Fatal(lr, err)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "ohmytai.db")); !os.IsNotExist(err) {
		t.Fatal("database created", err)
	}
}
