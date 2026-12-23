package supervisor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
)

var at = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// T-S1: first run asks for consent; nothing is opened or started before it.
func TestFirstRunConsent(t *testing.T) {
	r := newRig(t, "", nil)
	s := r.run(r.deps())
	st := r.waitPhase(ConsentNeeded)
	if r.opens.Load() != 0 || r.starts.Load() != 0 || r.feed.ran.Load() != 0 || !st.Paused || st.Consent {
		t.Fatalf("opened before consent: %+v", st)
	}
	if _, e := s.SetPaused(false, st.CaptureRev); e == nil || e.Code != ipc.CodeUnavailable {
		t.Fatalf("resume must not replace consent: %v", e)
	}
	if _, e := s.Retry(st.StatusRev); e == nil || e.Code != ipc.CodeUnavailable {
		t.Fatalf("retry must not replace consent: %v", e)
	}
	initial, _ := s.SettingsGet()
	if initial.Settings.Mode != settings.Automatic {
		t.Fatal("first-run scope")
	}
	if _, e := s.SettingsUpdate(initial.Rev, Patch{Scope: &ScopePatch{Mode: settings.Selected}}); e != nil {
		t.Fatal(e)
	}
	st = s.Status()
	if _, e := s.ConsentGrant(st.StatusRev, settings.ConsentTextVersion); e == nil || e.Code != ipc.CodeNoApps {
		t.Fatalf("empty catalog: %v", e)
	}
	view, _ := s.SettingsGet()
	auto := true
	if _, e := s.SettingsUpdate(view.Rev, Patch{Autostart: &auto}); e == nil || e.Code != ipc.CodeUnavailable {
		t.Fatalf("only the catalog may change before consent: %v", e)
	}
	apps := []AppPatch{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
	if _, e := s.SettingsUpdate(view.Rev, Patch{Apps: &apps}); e != nil {
		t.Fatal(e)
	}
	bad := []AppPatch{{Exe: `C:\x\editor.exe`, Name: "Editor"}}
	if _, e := s.SettingsUpdate(view.Rev+1, Patch{Apps: &bad}); e == nil || e.Code != ipc.CodeInvalid {
		t.Fatalf("path accepted: %v", e)
	}
	st = s.Status()
	if _, e := s.ConsentGrant(st.StatusRev-1, settings.ConsentTextVersion); e == nil || e.Code != ipc.CodeConflict {
		t.Fatalf("stale statusRev: %v", e)
	}
	if _, e := s.ConsentGrant(st.StatusRev, settings.ConsentTextVersion+1); e == nil || e.Code != ipc.CodeConflict {
		t.Fatalf("other text version: %v", e)
	}
	if r.opens.Load() != 0 {
		t.Fatal("opened before consent")
	}
	if _, e := s.ConsentGrant(st.StatusRev, settings.ConsentTextVersion); e != nil {
		t.Fatal(e)
	}
	st = r.waitPhase(Recording)
	if st.Paused || !st.Consent || st.FirstDate == "" {
		t.Fatalf("%+v", st)
	}
	s.Stop()
	if res, ok := r.waitResult(5 * time.Second); !ok || res.Code != 0 {
		t.Fatal(res, ok)
	}
	if r.lock.rels.Load() != 1 {
		t.Fatal("lock not released")
	}
	if settings.State.MarkerPresent(settings.State{Dir: filepath.Join(r.dir, "state")}) {
		t.Fatal("run marker left after clean exit")
	}
}

// T-S4: normal exit drains the accepted seconds; exit 0; V2 has them.
func TestNormalExitDrains(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	s := r.run(r.deps())
	r.waitPhase(Recording)
	r.push(at, 40)
	time.Sleep(100 * time.Millisecond)
	s.Stop()
	res, ok := r.waitResult(5 * time.Second)
	if !ok || res.Code != 0 || res.Reason != "ok" {
		t.Fatal(res, ok)
	}
	if got := dayTotal(t, filepath.Join(r.dir, "ohmytai.db"), "2026-12-01"); got != 40 {
		t.Fatalf("V2 seconds %d, want 40", got)
	}
	le := settings.State{Dir: filepath.Join(r.dir, "state")}.ReadLastExit()
	if le == nil || le.Code != 0 || le.Reason != "ok" {
		t.Fatal(le)
	}
	// stop sub-steps were visible in order
	var steps []string
	for _, st := range r.stats {
		if st.Stop != nil && (len(steps) == 0 || steps[len(steps)-1] != *st.Stop) {
			steps = append(steps, *st.Stop)
		}
	}
	if strings.Join(steps, ",") != "reads,saving,releasing,closing,done" {
		t.Fatalf("stop steps %v", steps)
	}
}

// T-S5: a blocked provider holds Done; the Store stays open and the lock
// held; the phase stays visible; release lets it finish with exit 0.
func TestExitWaitsForDone(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	r.feed.hold = make(chan struct{})
	s := r.run(r.deps())
	r.waitPhase(Recording)
	r.push(at, 20)
	time.Sleep(100 * time.Millisecond)
	s.Stop()
	time.Sleep(500 * time.Millisecond)
	st := s.Status()
	if st.Phase != Stopping || st.Stop == nil || *st.Stop != "releasing" {
		t.Fatalf("%+v", st)
	}
	if _, ok := r.waitResult(200 * time.Millisecond); ok {
		t.Fatal("exited before Done")
	}
	if r.lock.rels.Load() != 0 {
		t.Fatal("lock released before Done")
	}
	if _, e := s.SetPaused(true, st.CaptureRev); e == nil || e.Code != ipc.CodeUnavailable {
		t.Fatal("commands must see stopping", e)
	}
	close(r.feed.hold)
	res, ok := r.waitResult(5 * time.Second)
	if !ok || res.Code != 0 {
		t.Fatal(res, ok)
	}
	if got := dayTotal(t, filepath.Join(r.dir, "ohmytai.db"), "2026-12-01"); got != 20 {
		t.Fatalf("V2 seconds %d", got)
	}
}

// T-S3 and T-I8: pause revokes at once, resume needs a save, a stale
// captureRev is refused, a pause that cannot be saved still holds.
func TestPauseResumeAndSaveFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	s := r.run(r.deps())
	st := r.waitPhase(Recording)
	base := st.CaptureRev
	p, e := s.SetPaused(true, base)
	if e != nil || !p.Paused || !p.Saved || p.CaptureRev != base+1 {
		t.Fatal(p, e)
	}
	// a late resume based on the old revision loses (W10), three times
	for range 3 {
		if _, e := s.SetPaused(false, base); e == nil || e.Code != ipc.CodeConflict || e.Extra["paused"] != true {
			t.Fatal(e)
		}
	}
	if !s.Status().Paused {
		t.Fatal("late resume applied")
	}
	// same value is idempotent
	if p2, e := s.SetPaused(true, 0); e != nil || p2.CaptureRev != p.CaptureRev {
		t.Fatal(p2, e)
	}
	if p3, e := s.SetPaused(false, p.CaptureRev); e != nil || p3.Paused {
		t.Fatal(p3, e)
	}
	// make saving fail
	if err := os.Chmod(r.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(r.dir, 0o700)
	cur := s.Status().CaptureRev
	p4, e := s.SetPaused(true, cur)
	if e != nil || !p4.Paused || p4.Saved {
		t.Fatal("pause must hold when saving fails", p4, e)
	}
	if st := s.Status(); st.Settings != "unsaved" || !st.Paused {
		t.Fatalf("%+v", st)
	}
	if _, e := s.SetPaused(false, p4.CaptureRev); e == nil || e.Code != ipc.CodeStorage {
		t.Fatal("resume must not apply without a save", e)
	}
	if !s.Status().Paused {
		t.Fatal("resumed without saving")
	}
	// saving works again: the retry timer clears the flag
	os.Chmod(r.dir, 0o700)
	deadline := time.Now().Add(3 * time.Second)
	for s.Status().Settings != "ok" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if s.Status().Settings != "ok" {
		t.Fatal("unsaved pause was not retried")
	}
	set, _ := (&settings.Store{Path: filepath.Join(r.dir, "settings.json")}).Load()
	if !set.Settings.Paused {
		t.Fatal("pause not persisted by retry")
	}
	s.Stop()
	if res, ok := r.waitResult(5 * time.Second); !ok || res.Code != 0 {
		t.Fatal(res)
	}
}

// T-S3b and R9: an unsaved pause followed by a crash, or any unproven
// previous end, starts paused and says so.
func TestUncleanStartsPaused(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, false)
	// leave a run marker as a crashed run would
	if err := (settings.State{Dir: filepath.Join(dir, "state")}).WriteMarker(settings.RunMarker{Since: "x"}); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, dir, nil)
	s := r.run(r.deps())
	st := r.waitPhase(Paused)
	if !st.Unclean || !st.Paused {
		t.Fatalf("%+v", st)
	}
	set, _ := (&settings.Store{Path: filepath.Join(dir, "settings.json")}).Load()
	if !set.Settings.Paused {
		t.Fatal("forced pause not persisted")
	}
	if _, e := s.SetPaused(false, st.CaptureRev); e != nil {
		t.Fatal(e)
	}
	if st := s.Status(); st.Unclean || st.Paused {
		t.Fatalf("%+v", st)
	}
	s.Stop()
	r.waitResult(5 * time.Second)

	// last-exit with settingsUnsaved also forces a pause
	dir2 := t.TempDir()
	writeSettings(t, dir2, false)
	(settings.State{Dir: filepath.Join(dir2, "state")}).WriteLastExit(settings.LastExit{Reason: "ok", SettingsUnsaved: true})
	r2 := newRig(t, dir2, nil)
	r2.run(r2.deps())
	if st := r2.waitPhase(Paused); !st.Unclean {
		t.Fatalf("%+v", st)
	}
	r2.sup.Stop()
	r2.waitResult(5 * time.Second)
}

// T-S3c: a corrupt settings file is kept byte for byte and defaults apply.
func TestCorruptSettings(t *testing.T) {
	dir := t.TempDir()
	junk := []byte("{not json")
	os.WriteFile(filepath.Join(dir, "settings.json"), junk, 0o600)
	r := newRig(t, dir, nil)
	s := r.run(r.deps())
	st := r.waitPhase(ConsentNeeded)
	if !st.Paused || st.Consent || st.Settings != "reset" {
		t.Fatalf("%+v", st)
	}
	m, _ := filepath.Glob(filepath.Join(dir, "settings.json.bad-*"))
	if len(m) != 1 {
		t.Fatal(m)
	}
	if b, _ := os.ReadFile(m[0]); !bytes.Equal(b, junk) {
		t.Fatal("bad file changed")
	}
	s.Stop()
	r.waitResult(5 * time.Second)
}

// T-S2 and T-S2b: two supervisors on one library; one records, one stands
// by, and the standby takes over with settings re-read from disk.
func TestStandbyTakeover(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, false)
	lock := &lockTable{}
	a := newRig(t, dir, lock)
	a.run(a.deps())
	a.waitPhase(Recording)
	b := newRig(t, dir, lock)
	b.run(b.deps())
	b.waitPhase(Standby)
	if b.opens.Load() != 0 {
		t.Fatal("standby opened the store")
	}
	if _, e := b.sup.SettingsGet(); e == nil {
		t.Fatal("standby exposes settings")
	}
	// meanwhile A's user pauses: B must use the new preference
	stA := a.sup.Status()
	if _, e := a.sup.SetPaused(true, stA.CaptureRev); e != nil {
		t.Fatal(e)
	}
	a.sup.Stop()
	if res, _ := a.waitResult(5 * time.Second); res.Code != 0 {
		t.Fatal(res)
	}
	st := b.waitPhase(Paused, Recording)
	if st.Phase != Paused {
		t.Fatalf("took over with a stale in-memory copy: %+v", st)
	}
	b.sup.Stop()
	if res, _ := b.waitResult(5 * time.Second); res.Code != 0 {
		t.Fatal(res)
	}
	// standby that exits writes nothing shared
	c := newRig(t, dir, &lockTable{held: true})
	c.run(c.deps())
	c.waitPhase(Standby)
	before, _ := os.ReadFile(filepath.Join(dir, "state", "last-exit.json"))
	c.sup.Stop()
	c.waitResult(5 * time.Second)
	after, _ := os.ReadFile(filepath.Join(dir, "state", "last-exit.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("standby wrote last-exit")
	}
}

// T-S6 and T-S6b: a session that ends with ErrWrite closes the Store after
// Done and reports storage_error; retry reopens; exit reports 10.
func TestWriteFailureAndRetry(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	first := true
	real := r.start
	r.start = func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error) {
		if first {
			first = false
			// a closed store reports ErrWrite on the first complete second
			if err := st.CloseContext(context.Background()); err != nil {
				return nil, err
			}
		}
		return real(ctx, st, cfg)
	}
	s := r.run(r.deps())
	r.waitPhase(Recording)
	r.push(at, 3)
	st := r.waitPhase(StorageError)
	if st.Code != "write" {
		t.Fatalf("%+v", st)
	}
	if _, e := s.ReadDay(context.Background(), "2026-12-01", 1); e == nil || e.Code != ipc.CodeUnavailable {
		t.Fatal("read while the store is closed", e)
	}
	if _, e := s.Retry(st.StatusRev); e != nil {
		t.Fatal(e)
	}
	r.waitPhase(Recording)
	if r.opens.Load() != 2 {
		t.Fatal("retry did not reopen", r.opens.Load())
	}
	r.push(at.Add(time.Hour), 5)
	time.Sleep(100 * time.Millisecond)
	s.Stop()
	res, _ := r.waitResult(5 * time.Second)
	if res.Code != 10 || res.Reason != "write_failed" {
		t.Fatal("a write failure must be reported at exit", res)
	}
}

// T-S7: source failures back off three times on the open Store, then stop
// in source_error; retry restarts the session only.
func TestSourceRetry(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	r.feed.fail = errSynthetic
	s := r.run(r.deps())
	st := r.waitPhase(SourceError)
	if r.opens.Load() != 1 || r.starts.Load() != 4 {
		t.Fatalf("opens %d starts %d", r.opens.Load(), r.starts.Load())
	}
	// history stays readable in source_error
	if _, e := s.ReadDay(context.Background(), "2026-12-01", 1); e != nil {
		t.Fatal(e)
	}
	r.feed.fail = nil
	if _, e := s.Retry(st.StatusRev); e != nil {
		t.Fatal(e)
	}
	r.waitPhase(Recording)
	if r.opens.Load() != 1 {
		t.Fatal("store reopened")
	}
	s.Stop()
	if res, _ := r.waitResult(5 * time.Second); res.Code != 11 {
		t.Fatal("source failure must be reported", res)
	}
	le := r.deps().State.ReadLastExit()
	if le == nil || len(le.Faults) != 1 || le.Faults[0].Kind != "Source" || le.Faults[0].Count != 4 {
		t.Fatal("lost or double-counted source faults", le)
	}
}

// T-S8: a leftover -journal gives recovery_needed and is left untouched.
func TestJournalRecovery(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, false)
	db := filepath.Join(dir, "ohmytai.db")
	os.WriteFile(db, nil, 0o600)
	j := db + "-journal"
	os.WriteFile(j, []byte("journal bytes"), 0o600)
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	os.Chtimes(j, old, old)
	r := newRig(t, dir, nil)
	s := r.run(r.deps())
	st := r.waitPhase(RecoveryNeed)
	fi, _ := os.Stat(j)
	b, _ := os.ReadFile(j)
	if string(b) != "journal bytes" || !fi.ModTime().Equal(old) || st.Code != "recovery_needed" {
		t.Fatal("journal touched", st)
	}
	s.Stop()
	if res, _ := r.waitResult(5 * time.Second); res.Code != 0 {
		t.Fatal(res)
	}
}

// T-S10: an empty program list reaching collector.Start is ErrConfig; the
// Store is closed and config_error shown.
func TestEmptyConfig(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	r.start = func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error) {
		return collector.Start(ctx, st, collector.Config{})
	}
	s := r.run(r.deps())
	if st := r.waitPhase(ConfigError); st.Code != "config" {
		t.Fatalf("%+v", st)
	}
	// the store was closed: a second Open of the same file works
	st, err := activity.Open(filepath.Join(r.dir, "ohmytai.db"), activity.Rules{Apps: map[string]activity.Rule{"Editor": {}}})
	if err != nil {
		t.Fatal("store not closed", err)
	}
	st.CloseContext(context.Background())
	s.Stop()
	r.waitResult(5 * time.Second)
}

// T-S9: exit from every phase follows the branches and never closes early.
func TestExitFromEveryPhase(t *testing.T) {
	t.Run("opening", func(t *testing.T) {
		r := newRig(t, "", nil)
		writeSettings(t, r.dir, false)
		entered, gate := make(chan struct{}), make(chan struct{})
		r.open = func(p string, rules activity.Rules) (*activity.Store, error) {
			close(entered)
			<-gate
			return activity.Open(p, rules)
		}
		s := r.run(r.deps())
		// Opening is announced before the helper starts. A stop in that
		// interval can legitimately cancel Open without owning a store.
		// This case exercises an actual in-flight, blocked Open.
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			close(gate)
			s.Stop()
			t.Fatal("Open was not entered")
		}
		r.waitPhase(Opening)
		s.Stop()
		if _, ok := r.waitResult(150 * time.Millisecond); ok || r.lock.rels.Load() != 0 {
			close(gate)
			t.Fatal("exited while opening")
		}
		close(gate)
		res, ok := r.waitResult(5 * time.Second)
		if !ok || res.Code != 0 || r.lock.rels.Load() != 1 || r.opens.Load() != 1 || r.starts.Load() != 0 {
			t.Fatal(res, ok)
		}
	})
	t.Run("reconfiguring", func(t *testing.T) {
		r := newRig(t, "", nil)
		writeSettings(t, r.dir, false)
		r.feed.hold = make(chan struct{})
		s := r.run(r.deps())
		r.waitPhase(Recording)
		view, _ := s.SettingsGet()
		apps := []AppPatch{{Exe: "editor.exe", Name: "Editor", Category: "Study"}}
		res, e := s.SettingsUpdate(view.Rev, Patch{Apps: &apps})
		if e != nil || !res.Reconfiguring {
			t.Fatal(res, e)
		}
		r.waitPhase(Reconfiguring)
		if _, e := s.ReadDay(context.Background(), "2026-12-01", 1); e == nil || e.Code != ipc.CodeUnavailable {
			t.Fatal("read while reconfiguring", e)
		}
		s.Stop()
		if _, ok := r.waitResult(300 * time.Millisecond); ok {
			t.Fatal("exited before the old Done")
		}
		close(r.feed.hold)
		out, ok := r.waitResult(5 * time.Second)
		if !ok || out.Code != 0 {
			t.Fatal(out, ok)
		}
		if r.opens.Load() != 1 {
			t.Fatal("reopened during exit")
		}
	})
	t.Run("consent_needed", func(t *testing.T) {
		r := newRig(t, "", nil)
		r.run(r.deps())
		r.waitPhase(ConsentNeeded)
		r.sup.Stop()
		if res, ok := r.waitResult(5 * time.Second); !ok || res.Code != 0 || r.opens.Load() != 0 {
			t.Fatal(res)
		}
	})
}

// Catalog change while recording reopens with the new rules (reconfigure).
func TestReconfigureUsesNewRules(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	s := r.run(r.deps())
	r.waitPhase(Recording)
	r.push(at, 10)
	time.Sleep(100 * time.Millisecond)
	view, _ := s.SettingsGet()
	apps := []AppPatch{{Exe: "editor.exe", Name: "Editor", Category: "Work"}, {Exe: "chat.exe", Name: "Chat", Category: "Communication"}}
	if _, e := s.SettingsUpdate(view.Rev, Patch{Apps: &apps}); e != nil {
		t.Fatal(e)
	}
	st := r.waitPhase(Recording)
	if st.StoreGen != 2 || st.Apps != 2 || r.opens.Load() != 2 {
		t.Fatalf("%+v opens=%d", st, r.opens.Load())
	}
	// removing every app is refused
	empty := []AppPatch{}
	view, _ = s.SettingsGet()
	if _, e := s.SettingsUpdate(view.Rev, Patch{Apps: &empty}); e == nil || e.Code != ipc.CodeNoApps {
		t.Fatal(e)
	}
	// stale rev
	if _, e := s.SettingsUpdate(view.Rev-1, Patch{Apps: &apps}); e == nil || e.Code != ipc.CodeConflict {
		t.Fatal(e)
	}
	rr, e := s.ReadDay(context.Background(), "2026-12-01", 1)
	if e != nil || rr.Day.Snapshot.Unified.TotalSeconds != 10 || rr.StoreGen != 2 {
		t.Fatal(rr.Day.Snapshot.Unified.TotalSeconds, e)
	}
	s.Stop()
	r.waitResult(5 * time.Second)
}

// Changes reach the host with the data version; day.read returns it.
func TestChangesAndVersions(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	s := r.run(r.deps())
	r.waitPhase(Recording)
	r.push(at, 15)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		n := len(r.chgs)
		r.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.mu.Lock()
	if len(r.chgs) == 0 {
		r.mu.Unlock()
		t.Fatal("no change")
	}
	c := r.chgs[len(r.chgs)-1]
	r.mu.Unlock()
	rr, e := s.ReadDay(context.Background(), "2026-12-01", 1)
	if e != nil || rr.DataRev < c.DataVersion || rr.Day.Version != 2 {
		t.Fatal(rr.DataRev, c.DataVersion, e)
	}
	if _, e := s.ReadDay(context.Background(), "2026-12-01", 2); e == nil || e.Code != ipc.CodeZoneStale {
		t.Fatal(e)
	}
	if _, e := s.ReadDay(context.Background(), "2026-02-30", 1); e == nil || e.Code != ipc.CodeBadDate {
		t.Fatal(e)
	}
	s.Stop()
	r.waitResult(5 * time.Second)
}

// T-R2: a read that blocks and ignores cancellation keeps the gate; later
// reads get busy; read:stalled shows; exit waits for it before closing.
func TestStalledRead(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	d := r.deps()
	d.ReadDay = func(ctx context.Context, st *activity.Store, date string, loc *time.Location) (dayview.Day, uint64, error) {
		select {
		case entered <- struct{}{}:
			<-release // ignores ctx
		default:
		}
		return dayview.ReadDayVersioned(context.Background(), st, date, loc)
	}
	s := r.run(d)
	r.waitPhase(Recording)
	t0 := time.Now()
	_, e := s.ReadDay(context.Background(), "2026-12-01", 1)
	if e == nil || e.Code != ipc.CodeTimeout || time.Since(t0) > time.Second {
		t.Fatal("first read must time out", e)
	}
	if _, e := s.ReadDay(context.Background(), "2026-12-01", 1); e == nil || e.Code != ipc.CodeBusy {
		t.Fatal("gate released before the read returned", e)
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.Status().Read != "stalled" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if s.Status().Read != "stalled" {
		t.Fatal("no stalled status")
	}
	s.Stop()
	time.Sleep(600 * time.Millisecond)
	if _, ok := r.waitResult(10 * time.Millisecond); ok {
		t.Fatal("closed while a read was running")
	}
	close(release)
	res, ok := r.waitResult(5 * time.Second)
	if !ok || res.Code != 0 || !res.ReadStalled {
		t.Fatal(res, ok)
	}
	le := settings.State{Dir: filepath.Join(r.dir, "state")}.ReadLastExit()
	if le == nil || !le.ReadStalled {
		t.Fatal(le)
	}
}

// T-S9 (340 §6.5): session end waits only its budget, records a pending
// exit without closing early, keeps the marker; a later finish overwrites.
func TestEndSessionBudget(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	r.feed.hold = make(chan struct{})
	s := r.run(r.deps())
	r.waitPhase(Recording)
	r.push(at, 5)
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	s.EndSession(300 * time.Millisecond)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("EndSession blocked %v", d)
	}
	st := settings.State{Dir: filepath.Join(r.dir, "state")}
	le := st.ReadLastExit()
	if le == nil || le.Reason != "released_pending" || le.Code != -1 {
		t.Fatalf("pending last-exit %+v", le)
	}
	if !st.MarkerPresent() || r.lock.rels.Load() != 0 {
		t.Fatal("marker must stay and the lock must be held")
	}
	close(r.feed.hold)
	res, ok := r.waitResult(5 * time.Second)
	if !ok || res.Code != 0 {
		t.Fatal(res, ok)
	}
	if le := st.ReadLastExit(); le == nil || le.Reason != "ok" {
		t.Fatalf("final last-exit %+v", le)
	}
	if st.MarkerPresent() {
		t.Fatal("clean finish clears the marker")
	}
}

func TestEndSessionFinishesInBudget(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	s := r.run(r.deps())
	r.waitPhase(Recording)
	s.EndSession(4 * time.Second)
	select {
	case <-s.Finished():
	default:
		t.Fatal("not finished")
	}
	if le := (settings.State{Dir: filepath.Join(r.dir, "state")}).ReadLastExit(); le == nil || le.Reason != "ok" {
		t.Fatalf("%+v", le)
	}
}
