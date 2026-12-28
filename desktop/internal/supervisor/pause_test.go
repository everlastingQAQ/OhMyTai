package supervisor

// The timed pause: it ends by the clock, survives whatever ends the process,
// and in doubt has no end. The clock and the one timer are the test's.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	_ "time/tzdata"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/pause"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/zone"
)

type clock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*timer
}

type timer struct {
	after   time.Duration
	f       func()
	stopped bool
}

func newClock() *clock { return &clock{now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func (c *clock) after(d time.Duration, f func()) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &timer{after: d, f: f}
	c.timers = append(c.timers, t)
	return func() {
		c.mu.Lock()
		t.stopped = true
		c.mu.Unlock()
	}
}

// armed is how long the timers that are still set were set for.
func (c *clock) armed() (out []time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.timers {
		if !t.stopped {
			out = append(out, t.after)
		}
	}
	return out
}

// fire runs every timer ever set, also the ones taken back: a timer may be on
// its way as it is stopped.
func (c *clock) fire() {
	c.mu.Lock()
	all := slices.Clone(c.timers)
	c.mu.Unlock()
	for _, t := range all {
		t.f()
	}
}

type pausing struct {
	*rig
	clock *clock
	dir   string
}

// pausingRun starts a run over dir with a consented preference, or goes on with
// what is there.
func pausingRun(t *testing.T, dir string, c *clock, edit ...func(*Deps)) *pausing {
	t.Helper()
	if dir == "" {
		dir = t.TempDir()
		writeSettings(t, dir, false)
	}
	r := &pausing{rig: newRig(t, dir, nil), clock: c, dir: dir}
	d := r.deps()
	d.Now, d.AfterFunc = c.Now, c.after
	for _, f := range edit {
		f(&d)
	}
	r.run(d)
	r.waitPhase(Recording, Paused)
	t.Cleanup(func() { r.sup.Stop(); <-r.sup.Finished() })
	return r
}

func (r *pausing) choose(c pause.Choice) PauseResult {
	r.t.Helper()
	out, e := r.sup.PauseFor(c, r.sup.Status().CaptureRev)
	if e != nil {
		r.t.Fatal(e)
	}
	return out
}

// settle returns once the loop has handled what was sent to it before.
func (r *pausing) settle() {
	r.t.Helper()
	if _, e := r.sup.local().call(func() (any, *ipc.Error) { return nil, nil }); e != nil {
		r.t.Fatal(e)
	}
}

func (r *pausing) is(phase, resumes string) Status {
	r.t.Helper()
	r.settle()
	st := r.sup.Status()
	if st.Phase != phase || st.Resumes != resumes {
		r.t.Fatalf("phase %s resumes %q; want %s %q (%+v)", st.Phase, st.Resumes, phase, resumes, st)
	}
	return st
}

func (r *pausing) saved() settings.Settings {
	r.t.Helper()
	lr, err := (&settings.Store{Path: filepath.Join(r.dir, "settings.json")}).Load()
	if err != nil || lr.Reset {
		r.t.Fatal("settings", err)
	}
	return lr.Settings
}

func (r *pausing) record() (pause.End, bool) {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(r.dir, "state", settings.PauseEndFile))
	if errors.Is(err, os.ErrNotExist) {
		return pause.End{}, false
	}
	end, err := pause.Decode(b)
	if err != nil {
		r.t.Fatal(err, string(b))
	}
	return end, true
}

func keys(t *testing.T, path string) (out []string) {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(contents(t, path), &m); err != nil {
		t.Fatal(err)
	}
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestTimedPauseEndsByItself(t *testing.T) {
	for choice, c := range map[pause.Choice]struct {
		resumes string
		lasts   time.Duration
	}{pause.HalfHour: {"12:30", 30 * time.Minute}, pause.Hour: {"13:00", time.Hour}, pause.Tomorrow: {"明天", 12 * time.Hour}} {
		t.Run(string(choice), func(t *testing.T) {
			clk := newClock()
			r := pausingRun(t, "", clk)
			before := keys(t, filepath.Join(r.dir, "settings.json"))
			out := r.choose(choice)
			if !out.Paused || !out.Saved || out.Resumes != c.resumes {
				t.Fatal(out)
			}
			r.is(Paused, c.resumes)
			// The preference says paused and nothing more: an older program
			// reads it, and the end it does not know of is elsewhere.
			if after := keys(t, filepath.Join(r.dir, "settings.json")); !slices.Equal(after, before) || !r.saved().Paused {
				t.Fatal("settings.json changed shape", before, after)
			}
			end, ok := r.record()
			if !ok || end.Rev != r.saved().Rev || end.Consent != r.saved().Consent.At {
				t.Fatal(end, ok)
			}
			if got := clk.armed(); len(got) != 1 || got[0] != c.lasts {
				t.Fatal("timers", got)
			}
			// Early: it waits on.
			clk.advance(c.lasts - time.Second)
			clk.fire()
			r.is(Paused, c.resumes)
			if got := clk.armed(); len(got) != 1 || got[0] != time.Second {
				t.Fatal("timers", got)
			}
			clk.advance(time.Second)
			clk.fire()
			st := r.is(Recording, "")
			if st.Paused || st.CaptureRev != out.CaptureRev+1 || r.saved().Paused || len(clk.armed()) != 0 {
				t.Fatal(st, clk.armed())
			}
			if _, ok := r.record(); ok {
				t.Fatal("end left behind")
			}
		})
	}
}

// Asleep the timer does not run: whatever wakes the computer compares again.
func TestTimedPauseAfterSleep(t *testing.T) {
	for name, wake := range map[string]func(*pausing){
		"wake":   func(r *pausing) { r.sup.RecheckPause() },
		"minute": func(r *pausing) { r.sup.Minute(false) },
	} {
		t.Run(name, func(t *testing.T) {
			clk := newClock()
			r := pausingRun(t, "", clk)
			r.choose(pause.HalfHour)
			clk.advance(9 * time.Hour)
			wake(r)
			r.is(Recording, "")
		})
	}
}

func TestContinueEndsAnyPause(t *testing.T) {
	clk := newClock()
	r := pausingRun(t, "", clk)
	for _, c := range []pause.Choice{pause.HalfHour, pause.Tomorrow, pause.Open} {
		out := r.choose(c)
		back, e := r.sup.SetPaused(false, out.CaptureRev)
		if e != nil || back.Paused || back.Resumes != "" {
			t.Fatal(back, e)
		}
		r.is(Recording, "")
		if _, ok := r.record(); ok || len(clk.armed()) != 0 {
			t.Fatal("end left behind", clk.armed())
		}
	}
}

// The timer of an earlier pause must not end a later one.
func TestEarlierEndDoesNotResumeALaterPause(t *testing.T) {
	for _, second := range []pause.Choice{pause.Hour, pause.Open} {
		clk := newClock()
		r := pausingRun(t, "", clk)
		out := r.choose(pause.HalfHour)
		if _, e := r.sup.SetPaused(false, out.CaptureRev); e != nil {
			t.Fatal(e)
		}
		clk.advance(20 * time.Minute)
		r.choose(second)
		clk.advance(11 * time.Minute) // past the first end
		clk.fire()                    // the stopped timer too
		want := ""
		if second == pause.Hour {
			want = "13:20"
		}
		r.is(Paused, want)
	}
}

func TestChangingTheLengthOfAPause(t *testing.T) {
	clk := newClock()
	r := pausingRun(t, "", clk)
	out := r.choose(pause.HalfHour)
	longer := r.choose(pause.Hour)
	if longer.CaptureRev != out.CaptureRev+1 || longer.Resumes != "13:00" {
		t.Fatal(longer)
	}
	// 一直暂停 takes the end away, also by way of the old command.
	open, e := r.sup.SetPaused(true, longer.CaptureRev)
	if e != nil || open.Resumes != "" || open.CaptureRev != longer.CaptureRev+1 {
		t.Fatal(open, e)
	}
	if _, ok := r.record(); ok {
		t.Fatal("end left behind")
	}
	// Once without an end, asking the same again changes nothing.
	same, e := r.sup.SetPaused(true, 0)
	if e != nil || same.CaptureRev != open.CaptureRev {
		t.Fatal(same, e)
	}
	// A stale revision changes nothing.
	if _, e := r.sup.PauseFor(pause.HalfHour, out.CaptureRev); e == nil || e.Code != "conflict" {
		t.Fatal(e)
	}
	if _, e := r.sup.PauseFor("2h", open.CaptureRev); e == nil || e.Code != "bad_request" {
		t.Fatal(e)
	}
	clk.advance(48 * time.Hour)
	clk.fire()
	r.is(Paused, "")
}

// Whatever ends the run, the pause and its end are there in the next.
func TestTimedPauseAcrossRestarts(t *testing.T) {
	for name, c := range map[string]struct {
		kill    bool
		later   time.Duration
		phase   string
		resumes string
	}{
		"exit, before the end": {false, 10 * time.Minute, Paused, "12:30"},
		"exit, after the end":  {false, 3 * time.Hour, Recording, ""},
		"kill, before the end": {true, 10 * time.Minute, Paused, "12:30"},
		"kill, after the end":  {true, 3 * time.Hour, Recording, ""},
	} {
		t.Run(name, func(t *testing.T) {
			clk := newClock()
			r := pausingRun(t, "", clk)
			r.choose(pause.HalfHour)
			dir := r.dir
			if c.kill {
				dir = snapshot(t, r.dir, nil)
				if err := os.WriteFile(filepath.Join(dir, "state", settings.PauseEndFile), contents(t, filepath.Join(r.dir, "state", settings.PauseEndFile)), 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				r.stop()
			}
			clk.advance(c.later)
			next := pausingRun(t, dir, clk)
			deadline := time.Now().Add(5 * time.Second)
			for next.sup.Status().Phase != c.phase && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			next.is(c.phase, c.resumes)
			if next.saved().Paused != (c.phase == Paused) {
				t.Fatal("preference")
			}
		})
	}
}

// The preference is written first and the end second: whatever stands between
// the two, the pause stays and has no end.
func TestCrashBetweenTheTwoWrites(t *testing.T) {
	for name, between := range map[string]func(t *testing.T, path string, old []byte){
		"nothing written": func(t *testing.T, path string, _ []byte) { _ = os.Remove(path) },
		// The end of an earlier pause still lies there.
		"the earlier end": func(t *testing.T, path string, old []byte) {
			if err := os.WriteFile(path, old, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"half a record": func(t *testing.T, path string, old []byte) {
			if err := os.WriteFile(path, old[:len(old)/2], 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			clk := newClock()
			r := pausingRun(t, "", clk)
			path := filepath.Join(r.dir, "state", settings.PauseEndFile)
			out := r.choose(pause.HalfHour)
			old := contents(t, path)
			if _, e := r.sup.SetPaused(false, out.CaptureRev); e != nil {
				t.Fatal(e)
			}
			r.choose(pause.Hour)
			dir := snapshot(t, r.dir, nil)
			between(t, filepath.Join(r.dir, "state", settings.PauseEndFile), old)
			if b, err := os.ReadFile(path); err == nil {
				if err := os.WriteFile(filepath.Join(dir, "state", settings.PauseEndFile), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			clk.advance(5 * time.Hour)
			next := pausingRun(t, dir, clk)
			next.is(Paused, "")
		})
	}
}

// An end that cannot be written is no end; the pause holds and says so.
func TestEndThatCannotBeWritten(t *testing.T) {
	clk := newClock()
	r := pausingRun(t, "", clk)
	if err := os.MkdirAll(filepath.Join(r.dir, "state", settings.PauseEndFile, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	out := r.choose(pause.HalfHour)
	if !out.Paused || !out.Saved || out.Resumes != "" || len(clk.armed()) != 0 {
		t.Fatal(out, clk.armed())
	}
	if st := r.is(Paused, ""); st.EndsLost != 1 {
		t.Fatal(st.EndsLost)
	}
	clk.advance(time.Hour)
	r.sup.RecheckPause()
	r.is(Paused, "")
}

// The end goes along with every save. Where it cannot, what was said of it is
// taken back with that save, not at the next look at the clock.
func TestEndLostWithAChangeOfSettings(t *testing.T) {
	clk := newClock()
	r := pausingRun(t, "", clk, func(d *Deps) { d.Autostart = func(bool) error { return nil } })
	r.choose(pause.HalfHour)
	if st := r.is(Paused, "12:30"); st.EndsLost != 0 {
		t.Fatal(st.EndsLost)
	}
	path := filepath.Join(r.dir, "state", settings.PauseEndFile)
	if err := errors.Join(os.Remove(path), os.MkdirAll(filepath.Join(path, "x"), 0o700)); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, e := r.sup.SettingsUpdate(r.saved().Rev, Patch{Autostart: &on}); e != nil {
		t.Fatal(e)
	}
	if st := r.is(Paused, ""); st.EndsLost != 1 || len(clk.armed()) != 0 {
		t.Fatal(st.EndsLost, clk.armed())
	}
}

// An edit that was to narrow what is recorded and did not take: the pause must
// not go on into recording by itself, under the policy as it was.
func TestFailedRestrictiveEditDuringTimedPause(t *testing.T) {
	edits := map[string]Patch{
		"scope":   {Scope: &ScopePatch{Mode: settings.Selected}},
		"exclude": {Change: &AppChange{Action: "exclude", Exe: "editor.exe"}},
		"group":   {Group: &GroupChange{Action: "exclude", Head: "Editor"}},
	}
	// The file cannot be replaced; or the page is gone once it has been, and
	// the edit is taken back.
	for _, how := range []string{"save", "expired"} {
		for name, patch := range edits {
			t.Run(how+"/"+name, func(t *testing.T) {
				clk := newClock()
				r := pausingRun(t, "", clk)
				out := r.choose(pause.HalfHour)
				path := filepath.Join(r.dir, "settings.json")
				before := r.saved()
				var e *ipc.Error
				if how == "save" {
					restore := unwritable(t, path)
					_, e = r.sup.SettingsUpdate(before.Rev, patch)
					restore()
				} else {
					conn, detach := context.WithCancel(context.Background())
					defer detach()
					store := &settings.Store{Path: path}
					ctl := r.sup.Control(context.Background(), disconnectOnSave{conn, detach, store, before.Rev})
					_, e = ctl.SettingsUpdate(before.Rev, patch)
				}
				if e == nil {
					t.Fatal("the edit took")
				}
				st := r.is(Paused, "")
				if !st.Held || st.CaptureRev <= out.CaptureRev || len(clk.armed()) != 0 {
					t.Fatal(st, clk.armed())
				}
				if _, ok := r.record(); ok {
					t.Fatal("end left behind")
				}
				clk.advance(time.Hour)
				clk.fire()
				r.sup.RecheckPause()
				r.is(Paused, "")
				got := r.saved()
				if !got.Paused || got.Mode != before.Mode || got.Apps[0].Policy != before.Apps[0].Policy {
					t.Fatal(got)
				}
				// The user's own 继续 ends it, and the notice with it.
				if _, e := r.sup.SetPaused(false, r.sup.Status().CaptureRev); e != nil {
					t.Fatal(e)
				}
				if st := r.is(Recording, ""); st.Held {
					t.Fatal(st)
				}
			})
		}
	}
}

// Nothing is narrowed: a failed edit leaves the pause as it was chosen. So
// does a restrictive one that takes.
func TestEndKeptThroughOtherEdits(t *testing.T) {
	on := true
	for name, patch := range map[string]Patch{
		"failed autostart": {Autostart: &on},
		"failed rename":    {Change: &AppChange{Action: "edit", Exe: "editor.exe", Name: "Writer", Category: "Work"}},
		"saved exclude":    {Change: &AppChange{Action: "exclude", Exe: "editor.exe"}},
	} {
		t.Run(name, func(t *testing.T) {
			clk := newClock()
			r := pausingRun(t, "", clk, func(d *Deps) { d.Autostart = func(bool) error { return nil } })
			r.choose(pause.HalfHour)
			rev := r.saved().Rev
			restore := func() {}
			if strings.HasPrefix(name, "failed") {
				restore = unwritable(t, filepath.Join(r.dir, "settings.json"))
			}
			_, e := r.sup.SettingsUpdate(rev, patch)
			restore()
			if (e != nil) != strings.HasPrefix(name, "failed") {
				t.Fatal(e)
			}
			r.waitPhase(Paused)
			if st := r.is(Paused, "12:30"); st.Held {
				t.Fatal(st)
			}
			clk.advance(30 * time.Minute)
			clk.fire()
			r.waitPhase(Recording)
		})
	}
}

// unwritable puts a directory where the file is, until the returned function
// is called.
func unwritable(t *testing.T, path string) func() {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := errors.Join(os.Remove(path), os.WriteFile(path, b, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
}

// An older program knows paused and nothing else. It leaves the end lying; what
// it does to the preference decides.
func TestAfterAnOlderProgram(t *testing.T) {
	older := func(t *testing.T, dir string, changes ...bool) {
		t.Helper()
		st := &settings.Store{Path: filepath.Join(dir, "settings.json")}
		for _, paused := range changes {
			lr, err := st.Load()
			if err != nil || lr.Reset {
				t.Fatal("an older program cannot read the preference", err)
			}
			lr.Settings.Paused = paused
			if _, err := st.Save(lr.Settings); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, c := range map[string]struct {
		changes []bool
		phase   string
	}{
		// Resumed and paused again there: the earlier end does not reach it.
		"resumed and paused again": {[]bool{false, true}, Paused},
		// Saved for some other reason: the pause stays, without its end.
		"saved something": {[]bool{true}, Paused},
		"resumed":         {[]bool{false}, Recording},
		// Left as it was: the end it never knew of has passed.
		"left alone": {nil, Recording},
	} {
		t.Run(name, func(t *testing.T) {
			clk := newClock()
			r := pausingRun(t, "", clk)
			r.choose(pause.HalfHour)
			r.stop()
			older(t, r.dir, c.changes...)
			clk.advance(2 * time.Hour)
			next := pausingRun(t, r.dir, clk)
			deadline := time.Now().Add(5 * time.Second)
			for next.sup.Status().Phase != c.phase && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			next.is(c.phase, "")
		})
	}
}

// A record of a later layout, or one that is no record, is left where it is
// and means a pause without an end.
func TestUnusableRecords(t *testing.T) {
	for name, edit := range map[string]func([]byte) []byte{
		"newer":   func(b []byte) []byte { return []byte(`{"version":2,"rev":1,"later":true}`) },
		"garbage": func([]byte) []byte { return []byte("\x00\x00") },
		"consent": func(b []byte) []byte {
			e, _ := pause.Decode(b)
			e.Consent = "2020-01-01T00:00:00Z"
			return e.Encode()
		},
		"too long": func(b []byte) []byte {
			e, _ := pause.Decode(b)
			e.Until = e.From.Add(400 * time.Hour)
			return e.Encode()
		},
	} {
		t.Run(name, func(t *testing.T) {
			clk := newClock()
			r := pausingRun(t, "", clk)
			r.choose(pause.HalfHour)
			r.stop()
			path := filepath.Join(r.dir, "state", settings.PauseEndFile)
			bad := edit(contents(t, path))
			if err := os.WriteFile(path, bad, 0o600); err != nil {
				t.Fatal(err)
			}
			clk.advance(time.Hour)
			next := pausingRun(t, r.dir, clk)
			next.is(Paused, "")
			clk.advance(1000 * time.Hour)
			next.sup.RecheckPause()
			next.is(Paused, "")
		})
	}
}

// A run that left a change unsaved trusts no end from before.
func TestHeldMarkerDropsTheEnd(t *testing.T) {
	clk := newClock()
	r := pausingRun(t, "", clk)
	r.choose(pause.HalfHour)
	dir := snapshot(t, r.dir, nil)
	end := contents(t, filepath.Join(r.dir, "state", settings.PauseEndFile))
	if err := errors.Join(
		os.WriteFile(filepath.Join(dir, "state", settings.PauseEndFile), end, 0o600),
		(settings.State{Dir: filepath.Join(dir, "state")}).HoldMarker()); err != nil {
		t.Fatal(err)
	}
	clk.advance(time.Hour)
	next := pausingRun(t, dir, clk)
	next.is(Paused, "")
	if _, ok := next.record(); ok {
		t.Fatal("the end stayed for a later run to take up")
	}
}

func TestCorrectedClockWhilePaused(t *testing.T) {
	clk := newClock()
	r := pausingRun(t, "", clk)
	r.choose(pause.HalfHour)
	clk.advance(-time.Hour) // set back to before the pause began
	r.sup.RecheckPause()
	r.is(Paused, "")
	if _, ok := r.record(); ok {
		t.Fatal("end kept")
	}
	clk.advance(10 * time.Hour)
	r.sup.RecheckPause()
	r.is(Paused, "")
}

func TestZoneChangeWhilePaused(t *testing.T) {
	name := "Asia/Shanghai"
	var mu sync.Mutex
	z := zone.New(func() (string, *time.Location, error) {
		mu.Lock()
		defer mu.Unlock()
		loc, err := time.LoadLocation(name)
		return name, loc, err
	})
	move := func(to string) {
		mu.Lock()
		name = to
		mu.Unlock()
		z.Check()
	}
	clk := newClock() // 20:00 in Shanghai
	r := pausingRun(t, "", clk, func(d *Deps) { d.Zone = z })
	if out := r.choose(pause.Hour); out.Resumes != "21:00" {
		t.Fatal(out)
	}
	move("Europe/London")
	r.is(Paused, "13:00")
	r.choose(pause.Tomorrow)
	// Tokyo is past midnight at 16:00 UTC, which London is not.
	move("Asia/Tokyo")
	r.is(Paused, "明天")
	clk.advance(3*time.Hour + time.Second)
	r.sup.RecheckPause()
	r.is(Recording, "")
}

// The time has come and saving fails: the pause stays, says nothing of an end
// and is reported as overdue.
func TestResumeThatCannotBeSaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not bind root")
	}
	clk := newClock()
	r := pausingRun(t, "", clk)
	out := r.choose(pause.HalfHour)
	path := filepath.Join(r.dir, "settings.json")
	preference := contents(t, path)
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = os.Remove(path)
		_ = os.WriteFile(path, preference, 0o600)
	}()
	clk.advance(time.Hour)
	clk.fire()
	st := r.is(Paused, "")
	if !st.Overdue || st.CaptureRev != out.CaptureRev {
		t.Fatal(st)
	}
	clk.advance(time.Hour)
	clk.fire()
	r.is(Paused, "")
}

// Changing something else keeps the end, which moves to the new revision.
func TestOtherChangesKeepTheEnd(t *testing.T) {
	clk := newClock()
	r := pausingRun(t, "", clk)
	r.choose(pause.HalfHour)
	before := r.saved().Rev
	on := true
	if _, e := r.sup.SettingsUpdate(before, Patch{Autostart: &on}); e != nil {
		t.Fatal(e)
	}
	r.waitPhase(Paused)
	end, ok := r.record()
	if !ok || r.saved().Rev == before || end.Rev != r.saved().Rev {
		t.Fatal(end, ok, r.saved().Rev)
	}
	r.stop()
	next := pausingRun(t, r.dir, clk)
	next.is(Paused, "12:30")
}

// Replacing the data files keeps the pause there is, and brings no other end.
func TestReplacementKeepsTheCurrentPause(t *testing.T) {
	clk := newClock()
	r := pausingRun(t, "", clk)
	r.choose(pause.HalfHour)
	err := r.sup.Exclusive(func(context.Context) error {
		// As a restore does: the preference is rewritten, the pause as it was.
		st := &settings.Store{Path: filepath.Join(r.dir, "settings.json")}
		lr, err := st.Load()
		if err != nil {
			return err
		}
		_, err = st.Save(lr.Settings)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r.waitPhase(Paused)
	r.is(Paused, "12:30")
	if end, ok := r.record(); !ok || end.Rev != r.saved().Rev {
		t.Fatal(end, ok)
	}
}

func TestReminderOnlyForAPauseWithoutAnEnd(t *testing.T) {
	clk := newClock()
	r := pausingRun(t, "", clk)
	minutes := func(r *pausing, n int) (said int) {
		for range n {
			clk.advance(time.Minute)
			if r.sup.Minute(true) {
				said++
			}
		}
		return said
	}
	if minutes(r, 240) != 0 {
		t.Fatal("while recording")
	}
	r.choose(pause.Tomorrow)
	if minutes(r, 240) != 0 {
		t.Fatal("during a timed pause")
	}
	r.choose(pause.Open)
	if n := minutes(r, 170); n != 0 {
		t.Fatal("early", n)
	}
	if n := minutes(r, 20); n != 1 {
		t.Fatal("after three hours", n)
	}
	// Not again the same day, also by a later run.
	r.stop()
	next := pausingRun(t, r.dir, clk)
	next.is(Paused, "")
	if n := minutes(next, 600); n != 0 {
		t.Fatal("twice within a day", n)
	}
	if n := minutes(next, 24*60); n != 1 {
		t.Fatal("the next day", n)
	}
}

// A pause that could not be saved holds in memory and has no end: nothing on
// disk may end what the preference does not say.
func TestUnsavedPauseHasNoEnd(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not bind root")
	}
	clk := newClock()
	r := pausingRun(t, "", clk)
	path := filepath.Join(r.dir, "settings.json")
	preference := contents(t, path)
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = os.Remove(path)
		_ = os.WriteFile(path, preference, 0o600)
	}()
	out := r.choose(pause.HalfHour)
	if !out.Paused || out.Saved || out.Resumes != "" || len(clk.armed()) != 0 {
		t.Fatal(out, clk.armed())
	}
	if _, ok := r.record(); ok {
		t.Fatal("end written")
	}
	clk.advance(time.Hour)
	r.sup.RecheckPause()
	r.is(Paused, "")
}
