package supervisor

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
)

func TestDismissLastKeepsRecordingAndLeavesEvidence(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	d := r.deps()
	if err := d.State.WriteLastExit(settings.LastExit{Code: 11, Reason: "source_failed", Lost: 2, Unconfirmed: 1, At: at.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	s := r.run(d)
	st := r.waitPhase(Recording, Paused)
	if !st.Unclean || st.Paused || st.LastExit == nil || *st.LastExit != "source_failed" {
		t.Fatal(st)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(d.State.Dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	lastBefore, markerBefore, setBefore := read("previous-exit.json"), read("running.json"), ""
	if b, err := os.ReadFile(d.Settings.Path); err != nil {
		t.Fatal(err)
	} else {
		setBefore = string(b)
	}
	if _, err := s.DismissNotice("last", 0, 0); err != nil {
		t.Fatal(err)
	}
	after := s.Status()
	if after.Unclean || after.LastExit != nil || after.LastLost != 0 || after.LastUnconfirmed != 0 {
		t.Fatalf("last notice not cleared: %+v", after)
	}
	if after.Paused || after.Phase != Recording {
		t.Fatalf("dismiss changed recording: %+v", after)
	}
	b, err := os.ReadFile(d.Settings.Path)
	if err != nil || string(b) != setBefore || read("previous-exit.json") != lastBefore || read("running.json") != markerBefore {
		t.Fatal("dismiss modified files on disk")
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("stop timeout")
	}
}

func TestResumeClearsLastRunNotice(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	d := r.deps()
	if err := d.State.WriteLastExit(settings.LastExit{Code: 10, Reason: "write_failed", Lost: 3, At: at.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	s := r.run(d)
	st := r.waitPhase(Paused)
	if _, err := s.SetPaused(false, st.CaptureRev); err != nil {
		t.Fatal(err)
	}
	after := s.Status()
	if after.Paused || after.Phase != Recording || after.Unclean || after.LastExit != nil || after.LastLost != 0 {
		t.Fatalf("resume left last notice: %+v", after)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("stop timeout")
	}
}

// The write view is set by hand here. A live session publishes its own over it
// from another goroutine, so this runs without one: before consent.
func TestDismissWriteLossReappearsAndExitKeepsCounts(t *testing.T) {
	r := newRig(t, "", nil)
	d := r.deps()
	s := r.run(d)
	r.waitPhase(ConsentNeeded)
	s.update(func(st *Status) {
		st.Write = WriteView{State: "ok", Lost: 2, Unconfirmed: 1}
	})
	if _, err := s.DismissNotice("write", 1, 1); err == nil || err.Code != ipc.CodeConflict {
		t.Fatalf("stale write count accepted: %v", err)
	}
	if _, err := s.DismissNotice("write", 2, 1); err != nil {
		t.Fatal(err)
	}
	st := s.Status()
	if st.SeenLost != 2 || st.SeenUnconfirmed != 1 || st.Write.Lost != 2 || st.Write.Unconfirmed != 1 {
		t.Fatalf("unexpected counts after dismiss: %+v", st)
	}
	s.update(func(st *Status) { st.Write.Lost = 5 })
	if st := s.Status(); st.Write.Lost <= st.SeenLost {
		t.Fatalf("new loss did not exceed seen: %+v", st)
	}
	s.update(func(st *Status) { st.Write.Delayed = true })
	if _, err := s.DismissNotice("write", 5, 1); err == nil || err.Code != ipc.CodeConflict {
		t.Fatalf("live write fault dismissed: %v", err)
	}
	// Exit record keeps every lost/unconfirmed second even after dismissal.
	s.update(func(st *Status) {
		s.totals.lost = 5
		s.totals.unconfirmed = 1
		st.Write.Lost = 5
		st.Write.Unconfirmed = 1
		st.Write.Delayed = false
		s.writeFailed = true
	})
	if _, err := s.DismissNotice("write", 5, 1); err != nil {
		t.Fatal(err)
	}
	s.Stop()
	res, ok := r.waitResult(5 * time.Second)
	if !ok || res.Code != 10 {
		t.Fatalf("exit result=%+v ok=%v", res, ok)
	}
	le := d.State.ReadLastExit()
	if le == nil || le.Lost != 5 || le.Unconfirmed != 1 || le.Code != 10 {
		t.Fatalf("exit record lost counts: %+v", le)
	}
}

func TestDismissResetKeepsUnconsented(t *testing.T) {
	r := newRig(t, "", nil)
	d := r.deps()
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.Settings.Path, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := r.run(d)
	st := r.waitPhase(ConsentNeeded)
	if st.Settings != "reset" {
		t.Fatalf("expected reset, got %+v", st)
	}
	if _, err := s.DismissNotice("reset", 0, 0); err != nil {
		t.Fatal(err)
	}
	after := s.Status()
	if after.Settings != "ok" || after.Consent || !after.Paused || after.Phase != ConsentNeeded {
		t.Fatalf("reset dismiss altered state: %+v", after)
	}
	// Does not hide unsaved settings.
	s.update(func(st *Status) { st.Settings = "unsaved" })
	if _, err := s.DismissNotice("reset", 0, 0); err != nil {
		t.Fatal(err)
	}
	if s.Status().Settings != "unsaved" {
		t.Fatal("reset dismiss cleared unsaved")
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("stop timeout")
	}
}

func TestDismissSettledNotice(t *testing.T) {
	r := newRig(t, "", nil)
	d := r.deps()
	d.Settled = "first"
	s := r.run(d)
	st := r.waitPhase(ConsentNeeded)
	if st.Settled != "first" {
		t.Fatalf("expected settled=first, got %+v", st)
	}
	if _, err := s.DismissNotice("settled", 0, 0); err != nil {
		t.Fatal(err)
	}
	if after := s.Status(); after.Settled != "" || after.Phase != ConsentNeeded {
		t.Fatalf("settled not cleared: %+v", after)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("stop timeout")
	}
}
