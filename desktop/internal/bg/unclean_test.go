package bg

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/tray"
	"ohmytai/desktop/internal/uiproc"
)

// killedRun is a consented data directory left by a background that never finished.
func killedRun(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	layout := paths.In(dir)
	s := settings.Default()
	s.Consent = settings.Consent{Granted: true, At: "2026-12-01T00:00:00Z", TextVersion: settings.ConsentTextVersion}
	s.Paused = false
	s.Apps = []settings.App{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
	if err := paths.Ensure(layout, ""); err != nil {
		t.Fatal(err)
	}
	if err := (settings.State{Dir: layout.State}).WriteMarker(settings.RunMarker{Since: "previous"}); err != nil {
		t.Fatal(err)
	}
	if _, err := (&settings.Store{Path: layout.Settings}).Save(s); err != nil {
		t.Fatal(err)
	}
	return dir
}

// background starts as at login, never opening a window, and collects what
// the tray is asked to say.
func background(t *testing.T, dir string) (*world, *Host, <-chan string) {
	t.Helper()
	said := make(chan string, 8)
	w := launch(t, dir, false, func(o *Options, _ *world) { o.Notify = func(text string) { said <- text } })
	return w, <-w.host, said
}

// finish checks that no window was ever opened and ends the run.
func finish(t *testing.T, w *world, h *Host) {
	t.Helper()
	if len(w.spawns) != 0 {
		t.Error("opened a window")
	}
	h.Sup.Stop()
	select {
	case code := <-w.code:
		if code != 0 {
			t.Error("exit", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no exit")
	}
}

func told(said <-chan string, wait time.Duration) []string {
	var all []string
	for deadline := time.After(wait); ; {
		select {
		case text := <-said:
			all = append(all, text)
		case <-deadline:
			return all
		}
	}
}

func feedSeconds(w *world, at time.Time, n int) {
	for i := -1; i <= n; i++ {
		tick := uint64(100000 + (i+1000)*1000)
		w.feed.in <- observe.Sample{At: at.Add(time.Duration(i) * time.Second), Tick: tick, Input: uint32(tick), App: "Editor"}
	}
	for deadline := time.Now().Add(5 * time.Second); len(w.feed.in) > 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
}

func TestBackgroundStartAfterAKillRecordsAndSaysSo(t *testing.T) {
	dir := killedRun(t)
	w, h, said := background(t, dir)
	waitPhase(t, h, supervisor.Recording)
	if got := told(said, 500*time.Millisecond); len(got) != 1 || got[0] != "上次没有正常退出，已自动继续记录。" {
		t.Fatalf("%q", got)
	}
	feedSeconds(w, time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), 30)
	finish(t, w, h)
	if got := dayTotal(t, w.layout.DB, "2026-12-01"); got < 20 {
		t.Fatal("recorded", got)
	}

	// A run that ended properly says nothing.
	w, h, said = background(t, dir)
	waitPhase(t, h, supervisor.Recording)
	if got := told(said, 500*time.Millisecond); len(got) != 0 {
		t.Fatalf("%q", got)
	}
	finish(t, w, h)
}

func TestBackgroundSaysWhenTheDatabaseStopsRecording(t *testing.T) {
	for _, after := range []string{"killed", "clean"} {
		t.Run(after, func(t *testing.T) {
			dir := killedRun(t)
			layout := paths.In(dir)
			if after == "clean" {
				state := settings.State{Dir: layout.State}
				if err := state.ClearMarker(); err != nil {
					t.Fatal(err)
				}
				if err := state.WriteLastExit(settings.LastExit{Reason: "ok", At: "2026-12-01T00:00:00Z"}); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(layout.DB+"-journal", []byte("journal bytes"), 0o600); err != nil {
				t.Fatal(err)
			}
			w, h, said := background(t, dir)
			waitPhase(t, h, supervisor.RecoveryNeed)
			got := told(said, 500*time.Millisecond)
			if len(got) != 1 || !strings.HasSuffix(got[0], "现在没有在记录，请打开窗口处理。") || strings.Contains(got[0], "继续记录") {
				t.Fatalf("%q", got)
			}
			finish(t, w, h)
		})
	}
}

// A notification that never returns does not hold up recording or the exit.
func TestAStuckNotificationDoesNotStopRecording(t *testing.T) {
	dir := killedRun(t)
	stuck := make(chan struct{})
	t.Cleanup(func() { close(stuck) })
	called := make(chan struct{}, 1)
	w := launch(t, dir, false, func(o *Options, _ *world) {
		o.Notify = func(string) { called <- struct{}{}; <-stuck }
	})
	h := <-w.host
	waitPhase(t, h, supervisor.Recording)
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("not told")
	}
	feedSeconds(w, time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), 30)
	finish(t, w, h)
	if got := dayTotal(t, w.layout.DB, "2026-12-01"); got < 20 {
		t.Fatal("recorded", got)
	}
}

// cleanExit leaves the data directory as a run that ended properly would.
func cleanExit(t *testing.T, dir string, unsaved bool) {
	t.Helper()
	state := settings.State{Dir: paths.In(dir).State}
	if err := errors.Join(state.ClearMarker(), state.WriteLastExit(settings.LastExit{Reason: "ok", At: "2026-12-01T00:00:00Z", SettingsUnsaved: unsaved})); err != nil {
		t.Fatal(err)
	}
}

const unsavedText = "上次的设置没有保存成功，先暂停记录，确认后点“继续”。"

func TestAnUnsavedSettingIsGivenAsTheReason(t *testing.T) {
	dir := killedRun(t)
	cleanExit(t, dir, true)
	w, h, said := background(t, dir)
	st := waitPhase(t, h, supervisor.Paused)
	if got := told(said, 500*time.Millisecond); len(got) != 1 || got[0] != unsavedText {
		t.Fatalf("%q", got)
	}
	window := func() string { return tray.StatusText(viewOf(h.Sup.Status(), uiproc.Snapshot{})) }
	if !strings.Contains(window(), unsavedText) || tray.Label(viewOf(st, uiproc.Snapshot{})) != "已暂停" {
		t.Fatal(window())
	}
	if _, e := h.Sup.DismissNotice("last", 0, 0); e != nil || strings.Contains(window(), unsavedText) {
		t.Fatal(e, window())
	}
	finish(t, w, h)
}

// A pause the user made is not put down to the crash.
func TestTheUsersPauseIsNotBlamedOnTheCrash(t *testing.T) {
	st := supervisor.Status{Phase: supervisor.Paused, Paused: true, Consent: true, Unclean: true}
	if got := tray.Label(viewOf(st, uiproc.Snapshot{})); got != "已暂停" {
		t.Error(got)
	}
	if got := startupNotice(st); got != "上次没有正常退出。" {
		t.Error(got)
	}
}

// Once about the start, and once each time recording stops on an error.
func TestWhatTheTraySays(t *testing.T) {
	reason := "ok"
	recording := supervisor.Status{Phase: supervisor.Recording, Consent: true}
	after := supervisor.Status{Phase: supervisor.Recording, Consent: true, Unclean: true, LastExit: &reason}
	at := func(phase string) supervisor.Status {
		return supervisor.Status{Phase: phase, Consent: true, Unclean: true}
	}
	broken := supervisor.Status{Phase: supervisor.StorageError, Consent: true}
	stopped, on := "现在没有在记录，请打开窗口处理。", "上次没有正常退出，已自动继续记录。"
	for name, c := range map[string]struct {
		fromUser bool
		statuses []supervisor.Status
		want     []string
	}{
		"clean":             {false, []supervisor.Status{{Phase: supervisor.Starting}, recording, recording}, nil},
		"breaks later":      {false, []supervisor.Status{recording, broken, broken}, []string{stopped}},
		"breaks again":      {false, []supervisor.Status{recording, broken, recording, broken}, []string{stopped, stopped}},
		"still broken":      {false, []supervisor.Status{broken, {Phase: supervisor.Opening}, broken, {Phase: supervisor.SourceRetry}, broken}, []string{stopped}},
		"broken then again": {false, []supervisor.Status{broken, recording, broken}, []string{stopped, stopped}},
		"window shows":      {true, []supervisor.Status{broken, broken}, nil},
		"window closed":     {true, []supervisor.Status{recording, broken}, []string{stopped}},
		"waits its turn":    {false, []supervisor.Status{{Phase: supervisor.Standby}, {Phase: supervisor.Opening}, after}, []string{on}},
		"source retries":    {false, []supervisor.Status{at(supervisor.SourceRetry), after, at(supervisor.SourceRetry), after}, []string{on}},
		"late snapshot":     {false, []supervisor.Status{{Phase: supervisor.StorageError, StatusRev: 5}, {Phase: supervisor.Recording, StatusRev: 4}, {Phase: supervisor.StorageError, StatusRev: 6}}, []string{stopped}},
		// The recovery does not hide the rest of what the start has to say.
		"recovered":        {false, []supervisor.Status{{Phase: supervisor.Recording, Consent: true, Recovered: true}, {Phase: supervisor.Recording, Consent: true, Recovered: true}}, []string{recoveredNotice.In(lang.ZH)}},
		"recovered, held":  {false, []supervisor.Status{{Phase: supervisor.Paused, Paused: true, Consent: true, Recovered: true, Unclean: true, Held: true}}, []string{recoveredNotice.In(lang.ZH) + unsavedPause.In(lang.ZH)}},
		"recovered, shown": {true, []supervisor.Status{{Phase: supervisor.Paused, Paused: true, Consent: true, Recovered: true, Held: true}}, []string{recoveredNotice.In(lang.ZH)}},
		"never agreed":     {false, []supervisor.Status{{Phase: supervisor.ConsentNeeded, Paused: true}}, nil},
		"reset":            {false, []supervisor.Status{{Phase: supervisor.ConsentNeeded, Paused: true, Unclean: true, Settings: "reset"}}, []string{"上次没有正常退出。设置文件已损坏，已保留原件，需重新同意。"}},
	} {
		a := announcer{fromUser: c.fromUser}
		var got []string
		for _, st := range c.statuses {
			if text := a.next(st); text != "" {
				got = append(got, text)
			}
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A pause that lost its end is told once, each time it happens.
func TestALostEndIsToldOnce(t *testing.T) {
	a := announcer{}
	var told []int
	for i, lost := range []uint64{0, 1, 1, 2, 1, 2} {
		if a.lostEnd(supervisor.Status{Phase: supervisor.Paused, Paused: true, EndsLost: lost}) {
			told = append(told, i)
		}
	}
	if !slices.Equal(told, []int{1, 3}) {
		t.Fatal(told)
	}
}
