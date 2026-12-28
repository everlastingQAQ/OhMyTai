//go:build !windows

package supervisor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/settings"
)

// A recording run whose settings.json can be made to refuse every save.
type refusing struct {
	*rig
	dir, path, marker string
	preference        []byte
}

func refusingRig(t *testing.T, edit func(*Deps)) *refusing {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not bind root")
	}
	dir := t.TempDir()
	writeSettings(t, dir, false)
	r := &refusing{rig: newRig(t, dir, nil), dir: dir, path: filepath.Join(dir, "settings.json"), marker: filepath.Join(dir, "state", "running.json")}
	r.preference = contents(t, r.path)
	d := r.deps()
	if edit != nil {
		edit(&d)
	}
	r.run(d)
	r.waitPhase(Recording)
	t.Cleanup(func() { r.writable(true) })
	return r
}

// Nothing can be renamed over a directory.
func (r *refusing) block() {
	r.t.Helper()
	if err := errors.Join(os.Remove(r.path), os.Mkdir(r.path, 0o700)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *refusing) unblock() {
	r.t.Helper()
	if err := errors.Join(os.Remove(r.path), os.WriteFile(r.path, r.preference, 0o600)); err != nil {
		r.t.Fatal(err)
	}
}

// writable(false) stops any new file in state/; the marker itself stays open
// to an update in place, as on a full disk.
func (r *refusing) writable(on bool) {
	mode := os.FileMode(0o500)
	if on {
		mode = 0o700
	}
	_ = os.Chmod(filepath.Join(r.dir, "state"), mode)
}

func (r *refusing) pause() {
	r.t.Helper()
	if out, e := r.sup.SetPaused(true, r.sup.Status().CaptureRev); e != nil || out.Saved {
		r.t.Fatal(out, e)
	}
}

// Neither file can be replaced from the pause to the exit, as on a full disk.
func TestPauseSurvivesWhenNothingCanBeReplaced(t *testing.T) {
	r := refusingRig(t, nil)
	r.block()
	r.writable(false)
	r.pause()
	r.stop()
	r.writable(true)
	r.unblock()
	startsAs(t, r.dir, Paused)
}

// The mark that could not be made at the pause is made by a later retry.
func TestEveryFailedRetryMarksThePause(t *testing.T) {
	r := refusingRig(t, nil)
	whole := contents(t, r.marker)
	r.block()
	if err := os.Chmod(r.marker, 0o400); err != nil {
		t.Fatal(err)
	}
	r.writable(false)
	r.pause()
	r.writable(true)
	if err := os.Chmod(r.marker, 0o600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Second); string(contents(t, r.marker)) == string(whole) && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	killedNow := snapshot(t, r.dir, r.preference)
	r.stop()
	startsAs(t, killedNow, Paused)
}

// The record written when Windows will not wait says what is not saved.
func TestPendingExitRecordKeepsTheUnsavedPause(t *testing.T) {
	r := refusingRig(t, nil)
	r.block()
	r.pause()
	r.sup.savePending()
	le := r.deps().State.ReadLastExit()
	r.stop()
	if le == nil || le.Reason != "write_pending" || !le.SettingsUnsaved {
		t.Fatalf("%+v", le)
	}
}

// Killed while the pause is still being written.
func TestPauseSurvivesAKillDuringTheSave(t *testing.T) {
	r := refusingRig(t, nil)
	// Save reads categories.json first; a pipe there holds it at that point.
	categories := filepath.Join(r.dir, "categories.json")
	if err := syscall.Mkfifo(categories, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	rev := r.sup.Status().CaptureRev
	go func() { defer close(done); r.sup.SetPaused(true, rev) }()
	var pipe *os.File
	for deadline := time.Now().Add(5 * time.Second); pipe == nil; {
		if time.Now().After(deadline) {
			t.Fatal("the save never started")
		}
		// Opens only once the save is reading.
		pipe, _ = os.OpenFile(categories, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		time.Sleep(time.Millisecond)
	}
	killedNow := snapshot(t, r.dir, r.preference)
	pipe.Close()
	<-done
	r.stop()
	startsAs(t, killedNow, Paused)
}

// An app found but not saved is no pause: killed or stopped, the next run records.
func TestAnUnsavedDiscoveryIsNoPause(t *testing.T) {
	r := refusingRig(t, nil)
	r.block()
	r.sup.mu.Lock()
	catalog := r.sup.catalog
	r.sup.mu.Unlock()
	catalog.mu.Lock()
	catalog.confirmed = append(catalog.confirmed, settings.App{ID: "x", Exe: "viewer.exe", Name: "Viewer", Category: "Work", Policy: "Standard", Source: "catalog"})
	catalog.mu.Unlock()
	r.sup.discoveries <- struct{}{}
	for deadline := time.Now().Add(5 * time.Second); r.sup.Status().Settings != "unsaved"; {
		if time.Now().After(deadline) {
			t.Fatal("not attempted", r.sup.Status())
		}
		time.Sleep(5 * time.Millisecond)
	}
	killedNow := snapshot(t, r.dir, r.preference)
	r.stop()
	stopped := snapshot(t, r.dir, r.preference)
	if st := startsAs(t, killedNow, Recording); !st.Unclean {
		t.Fatal(st)
	}
	if st := startsAs(t, stopped, Recording); st.Unclean {
		t.Fatal("a normal exit reported as abnormal", st)
	}
}

// An older run's record is never passed off as the last one's.
func TestAKilledRunIsNotDescribedByTheOneBeforeIt(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, false)
	state := settings.State{Dir: filepath.Join(dir, "state")}
	if err := state.WriteLastExit(settings.LastExit{Code: 10, Reason: "write_failed", Lost: 3, At: at.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, dir, nil)
	r.run(r.deps())
	if st := r.waitPhase(Recording); st.LastExit == nil || *st.LastExit != "write_failed" {
		t.Fatal(st)
	}
	killedNow := snapshot(t, dir, nil)
	r.stop()
	if st := startsAs(t, killedNow, Recording); !st.Unclean || st.LastExit != nil || st.LastLost != 0 {
		t.Fatalf("%+v", st)
	}
}

func unagreed(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeSettings(t, dir, false)
	store := &settings.Store{Path: filepath.Join(dir, "settings.json")}
	lr, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	lr.Settings.Consent, lr.Settings.Paused = settings.Consent{}, true
	if _, err := store.Save(lr.Settings); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The request goes away while the storage check fails, so that neither the
// rollback nor the marker can be written.
func TestACanceledGrantNeverRecordsLater(t *testing.T) {
	dir := unagreed(t)
	r := newRig(t, dir, nil)
	d := r.deps()
	req, cancel := context.WithCancel(context.Background())
	defer cancel()
	checks := 0
	d.CheckStorage = func() error {
		if checks++; checks >= 2 {
			cancel()
			return errSynthetic
		}
		return nil
	}
	s := r.run(d)
	st := r.waitPhase(ConsentNeeded)
	if _, e := s.Control(req, context.Background()).ConsentGrant(st.StatusRev, settings.ConsentTextVersion); e == nil {
		t.Fatal("granted")
	}
	r.waitPhase(StorageError, ConsentNeeded)
	r.stop()
	startsAs(t, dir, Paused)
}

// A kill before the grant was accepted leaves nothing that records by itself;
// an accepted one is saved as recording, even if the database did not open.
func TestOnlyAnAcceptedGrantIsSavedAsRecording(t *testing.T) {
	for _, kind := range []string{"killed", "accepted", "database_refused"} {
		t.Run(kind, func(t *testing.T) {
			dir := unagreed(t)
			r := newRig(t, dir, nil)
			entered, release := make(chan struct{}), make(chan struct{})
			r.open = func(path string, rules activity.Rules) (*activity.Store, error) {
				close(entered)
				<-release
				if kind == "database_refused" {
					return nil, activity.ErrRecoveryNeeded
				}
				return activity.Open(path, rules)
			}
			s := r.run(r.deps())
			st := r.waitPhase(ConsentNeeded)
			done := make(chan struct{})
			go func() { defer close(done); s.ConsentGrant(st.StatusRev, settings.ConsentTextVersion) }()
			<-entered
			during := snapshot(t, dir, nil)
			close(release)
			<-done
			after, err := (&settings.Store{Path: filepath.Join(dir, "settings.json")}).Load()
			r.stop()
			if err != nil || !after.Settings.Consent.Granted || after.Settings.Paused {
				t.Fatal(after.Settings, err)
			}
			if kind == "killed" {
				startsAs(t, during, Paused)
			}
		})
	}
}

// set pauses or resumes with settings.json in order.
func (r *refusing) set(paused bool) {
	r.t.Helper()
	if out, e := r.sup.SetPaused(paused, r.sup.Status().CaptureRev); e != nil || !out.Saved {
		r.t.Fatal(out, e)
	}
}

// markerBecomes waits for retries to leave the marker as wanted.
func (r *refusing) markerBecomes(want []byte) {
	r.t.Helper()
	for deadline := time.Now().Add(2 * time.Second); string(contents(r.t, r.marker)) != string(want); {
		if time.Now().After(deadline) {
			r.t.Fatalf("marker is %q, want %q", contents(r.t, r.marker), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Pause and resume are saved, but the marker cannot be written back: it is
// tried again until it can, and a kill after that records.
func TestAFailedMarkerReleaseIsRetried(t *testing.T) {
	r := refusingRig(t, nil)
	whole := contents(t, r.marker)
	r.writable(false)
	r.set(true)
	r.set(false)
	r.markerBecomes(nil)
	r.writable(true)
	r.markerBecomes(whole)
	killedNow := snapshot(t, r.dir, nil)
	r.stop()
	startsAs(t, killedNow, Recording)
}

// Such a retry never gives up a pause that is still unsaved.
func TestTheMarkerRetryKeepsAnUnsavedPause(t *testing.T) {
	r := refusingRig(t, nil)
	whole := contents(t, r.marker)
	r.writable(false)
	r.set(true)
	r.set(false)
	r.block()
	r.pause()
	r.writable(true)
	time.Sleep(300 * time.Millisecond) // several retries
	r.markerBecomes(nil)
	r.unblock()
	r.markerBecomes(whole)
}
