package supervisor

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/desktop/internal/settings"
)

// killed leaves the run marker a process that never finished leaves behind.
func killed(t *testing.T, dir string) {
	t.Helper()
	if err := (settings.State{Dir: filepath.Join(dir, "state")}).WriteMarker(settings.RunMarker{Since: "x"}); err != nil {
		t.Fatal(err)
	}
}

// snapshot is the disk a kill at this instant would leave: the preference and
// the evidence, with settings.json as given when it cannot be read just now.
func snapshot(t *testing.T, from string, preference []byte) string {
	t.Helper()
	to := t.TempDir()
	if preference == nil {
		preference = contents(t, filepath.Join(from, "settings.json"))
	}
	if err := os.MkdirAll(filepath.Join(to, "state"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(to, "settings.json"), preference, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"state/running.json", "state/last-exit.json"} {
		b, err := os.ReadFile(filepath.Join(from, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := errors.Join(err, os.WriteFile(filepath.Join(to, name), b, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	return to
}

func contents(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (r *rig) stop() {
	r.t.Helper()
	r.sup.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		r.t.Fatal("stop timeout")
	}
}

// however the last run ended, a sound preference and database record on.
func TestUnprovenPreviousExitRecordsOn(t *testing.T) {
	for _, kind := range []string{"killed", "missing", "malformed", "pending", "duplicate", "unproven_close", "write", "source", "foreign", "bad_counts", "ok_with_loss"} {
		t.Run(kind, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeSettings(t, r.dir, false)
			d := r.deps()
			path := filepath.Join(d.State.Dir, "last-exit.json")
			var err error
			switch kind {
			case "killed":
				killed(t, r.dir)
			case "missing":
				err = os.Remove(path)
			case "malformed":
				err = os.WriteFile(path, []byte("{"), 0600)
			case "duplicate":
				err = os.WriteFile(path, []byte(`{"at":"2026-01-01T00:00:00Z","code":0,"reason":"ok","settingsUnsaved":true,"settingsUnsaved":false}`), 0600)
			case "pending":
				err = d.State.WriteLastExit(settings.LastExit{Code: -1, Reason: "write_pending", At: at.Format(time.RFC3339)})
			case "write":
				err = d.State.WriteLastExit(settings.LastExit{Code: 10, Reason: "write_failed", Lost: 2, Unconfirmed: 4, At: at.Format(time.RFC3339)})
			case "source":
				err = d.State.WriteLastExit(settings.LastExit{Code: 11, Reason: "source_failed", At: at.Format(time.RFC3339)})
			case "foreign":
				err = d.State.WriteLastExit(settings.LastExit{Code: 0, Reason: "unexpected raw message", At: at.Format(time.RFC3339)})
			case "bad_counts":
				err = d.State.WriteLastExit(settings.LastExit{Code: 0, Reason: "ok", Skipped: -1, At: at.Format(time.RFC3339)})
			case "ok_with_loss":
				err = d.State.WriteLastExit(settings.LastExit{Code: 0, Reason: "ok", Lost: 1, At: at.Format(time.RFC3339)})
			case "unproven_close":
				err = d.State.WriteLastExit(settings.LastExit{Code: 12, Reason: "close_failed", At: at.Format(time.RFC3339)})
			}
			if err != nil {
				t.Fatal(err)
			}
			before := contents(t, d.Settings.Path)
			r.run(d)
			st := r.waitPhase(Recording, Paused)
			r.stop()
			if st.Phase != Recording || !st.Unclean || st.Paused {
				t.Fatal(st)
			}
			if kind == "write" && (st.LastExit == nil || *st.LastExit != "write_failed" || st.LastLost != 2 || st.LastUnconfirmed != 4) {
				t.Fatal("missing previous counts", st)
			}
			if (kind == "foreign" || kind == "bad_counts") && st.LastExit != nil {
				t.Fatal("invalid evidence exposed", st)
			}
			if string(before) != string(contents(t, d.Settings.Path)) {
				t.Fatal("preference rewritten")
			}
		})
	}
}

// Two kills in a row both record on, and nothing fills the time between.
func TestRepeatedKillsRecordOnWithoutFillingGaps(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, false)
	var each int64
	for run := range 3 {
		r := newRig(t, dir, nil)
		s := r.run(r.deps())
		st := r.waitPhase(Recording, Paused)
		if st.Phase != Recording || st.Unclean != (run > 0) {
			t.Fatal(run, st)
		}
		r.push(at.Add(time.Duration(run)*time.Hour), 30)
		for deadline := time.Now().Add(5 * time.Second); len(r.feed.in) > 0 && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
		s.Stop()
		if _, ok := r.waitResult(5 * time.Second); !ok {
			t.Fatal("stop timeout")
		}
		total := dayTotal(t, filepath.Join(dir, "ohmytai.db"), at.Format("2006-01-02"))
		if run == 0 {
			each = total
		}
		if each < 20 || each > 32 || total != each*int64(run+1) {
			t.Fatal(run, each, total)
		}
		killed(t, dir)
	}
}

func TestUnprovenExitKeepsTheUsersPause(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, true)
	before := contents(t, filepath.Join(dir, "settings.json"))
	for range 2 {
		killed(t, dir)
		r := newRig(t, dir, nil)
		r.run(r.deps())
		st := r.waitPhase(Recording, Paused)
		r.stop()
		if st.Phase != Paused || !st.Paused || !st.Unclean {
			t.Fatal(st)
		}
	}
	if string(before) != string(contents(t, filepath.Join(dir, "settings.json"))) {
		t.Fatal("preference rewritten")
	}
}

// A database that is not fit stays closed and untouched.
func TestUnprovenExitLeavesABadDatabaseAlone(t *testing.T) {
	for kind, files := range map[string]map[string]string{
		"journal":   {"ohmytai.db": "", "ohmytai.db-journal": "journal bytes"},
		"not_ours":  {"ohmytai.db": "this is not a database at all, only text"},
		"truncated": {"ohmytai.db": "SQLite"},
	} {
		t.Run(kind, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeSettings(t, r.dir, false)
			killed(t, r.dir)
			for name, data := range files {
				if err := os.WriteFile(filepath.Join(r.dir, name), []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := contents(t, filepath.Join(r.dir, "settings.json"))
			r.run(r.deps())
			st := r.waitPhase(RecoveryNeed, Recording, Paused)
			r.stop()
			if st.Phase != RecoveryNeed || st.Code != "recovery_needed" || st.Paused || r.starts.Load() != 0 {
				t.Fatal(st)
			}
			for name, data := range files {
				if string(contents(t, filepath.Join(r.dir, name))) != data {
					t.Fatal("touched", name)
				}
			}
			if string(before) != string(contents(t, filepath.Join(r.dir, "settings.json"))) {
				t.Fatal("preference rewritten")
			}
		})
	}
}

func TestUnprovenExitNeverStandsInForConsent(t *testing.T) {
	for _, kind := range []string{"first_use", "damaged_settings"} {
		t.Run(kind, func(t *testing.T) {
			r := newRig(t, "", nil)
			if kind == "damaged_settings" {
				writeSettings(t, r.dir, false)
				if err := os.WriteFile(filepath.Join(r.dir, "settings.json"), []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			killed(t, r.dir)
			r.run(r.deps())
			st := r.waitPhase(ConsentNeeded, Recording, Paused)
			r.stop()
			if st.Phase != ConsentNeeded || st.Consent || r.opens.Load() != 0 || r.starts.Load() != 0 {
				t.Fatal(st)
			}
			if (st.Settings == "reset") != (kind == "damaged_settings") {
				t.Fatal(st)
			}
		})
	}
}

// The last run could not save a change, perhaps a pause: that one starts
// paused, once, and a normal exit is not called abnormal. After the user
// resumes, a later kill records on again.
func TestUnsavedChangeAtExitStartsPausedOnce(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, false)
	state := settings.State{Dir: filepath.Join(dir, "state")}
	if err := state.WriteLastExit(settings.LastExit{Reason: "ok", SettingsUnsaved: true, At: at.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, dir, nil)
	s := r.run(r.deps())
	st := r.waitPhase(Recording, Paused)
	if st.Phase != Paused || st.Unclean {
		t.Fatal(st)
	}
	stillPaused := snapshot(t, dir, nil)
	if _, e := s.SetPaused(false, st.CaptureRev); e != nil {
		t.Fatal(e)
	}
	resumed := snapshot(t, dir, nil)
	r.stop()
	for from, want := range map[string]string{stillPaused: Paused, resumed: Recording} {
		next := newRig(t, from, nil)
		next.run(next.deps())
		if got := next.waitPhase(Recording, Paused); got.Phase != want {
			t.Fatal(want, got)
		}
		next.stop()
	}
}

// A pause that could not be saved is still the user's pause after a kill,
// and once it is saved and undone it is forgotten.
func TestUnsavedPauseSurvivesAKill(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, false)
	path := filepath.Join(dir, "settings.json")
	preference := contents(t, path)
	r := newRig(t, dir, nil)
	s := r.run(r.deps())
	st := r.waitPhase(Recording)
	// Nothing can be renamed over a directory.
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
		t.Fatal(err)
	}
	if out, e := s.SetPaused(true, st.CaptureRev); e != nil || out.Saved {
		t.Fatal(out, e)
	}
	unsaved := snapshot(t, dir, preference)
	if err := errors.Join(os.Remove(path), os.WriteFile(path, preference, 0o600)); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); s.Status().Settings != "ok"; {
		if time.Now().After(deadline) {
			t.Fatal("never saved", s.Status())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, e := s.SetPaused(false, s.Status().CaptureRev); e != nil {
		t.Fatal(e)
	}
	resumed := snapshot(t, dir, nil)
	r.stop()
	for from, want := range map[string]string{unsaved: Paused, resumed: Recording} {
		next := newRig(t, from, nil)
		next.run(next.deps())
		if got := next.waitPhase(Recording, Paused); got.Phase != want {
			t.Fatal(want, got)
		}
		next.stop()
	}
}

func TestSettingsIOFailurePreservesPriorRun(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	d := r.deps()
	if err := d.State.WriteMarker(settings.RunMarker{Since: "previous"}); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(d.State.Dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	prev, marker := read("last-exit.json"), read("running.json")
	d.Settings.Path = r.dir
	s := r.run(d)
	if st := r.waitPhase(StorageError); st.Code != "settings_io" {
		t.Fatal(st)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok || r.lock.rels.Load() != 1 {
		t.Fatal("lock not released")
	}
	if prev != read("last-exit.json") || marker != read("running.json") {
		t.Fatal("replaced prior evidence")
	}
	if r.opens.Load() != 0 || r.starts.Load() != 0 {
		t.Fatal("started with unreadable settings")
	}
}

func startsAs(t *testing.T, dir, want string) Status {
	t.Helper()
	next := newRig(t, dir, nil)
	next.run(next.deps())
	st := next.waitPhase(Recording, Paused, ConsentNeeded)
	next.stop()
	if st.Phase != want {
		t.Fatalf("next start is %s, want %s: %+v", st.Phase, want, st)
	}
	return st
}

// The previous record cannot be moved away: recording goes on, and a later
// start is not told that old end again.
func TestAnExitRecordThatCannotBeSetAside(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, false)
	state := settings.State{Dir: filepath.Join(dir, "state")}
	if err := errors.Join(
		state.WriteLastExit(settings.LastExit{Code: 11, Reason: "source_failed", At: "2026-01-01T00:00:00Z"}),
		os.MkdirAll(filepath.Join(state.Dir, "previous-exit.json", "held"), 0o700)); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, dir, nil)
	d := r.deps()
	logged := make(chan string, 64)
	d.Logf = func(format string, _ ...any) {
		select {
		case logged <- format:
		default:
		}
	}
	r.run(d)
	st := r.waitPhase(Recording, Paused, StorageError)
	if st.Phase != Recording || st.LastExit == nil || *st.LastExit != "source_failed" {
		t.Fatal(st)
	}
	killedNow := snapshot(t, dir, nil)
	r.stop()
	seen := false
	for len(logged) > 0 {
		seen = <-logged == "last_exit_kept" || seen
	}
	if !seen {
		t.Fatal("not logged")
	}
	if next := startsAs(t, killedNow, Recording); next.LastExit != nil {
		t.Fatalf("told the older end again: %s", *next.LastExit)
	}
}
