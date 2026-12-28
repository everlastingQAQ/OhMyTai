//go:build !windows

package bg

import (
	"os"
	"testing"
	"time"

	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/tray"
)

func english(o *Options, _ *world) { o.SystemLanguage = func() string { return "en-US" } }

// shows waits for the tray to show what is asked of it.
func shows(t *testing.T, h *Host, what string, ok func(tray.View) bool) tray.View {
	t.Helper()
	var v tray.View
	for range 1000 {
		if v = h.Tray.Last(); ok(v) {
			return v
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the tray never showed %s: %+v", what, v)
	return v
}

// With nothing chosen the background follows Windows, from the first notice
// on.
func TestBackgroundFollowsTheSystemLanguage(t *testing.T) {
	said := make(chan string, 8)
	w := launch(t, killedRun(t), false, english, func(o *Options, _ *world) { o.Notify = func(text string) { said <- text } })
	h := <-w.host
	waitPhase(t, h, supervisor.Recording)
	if got := told(said, 500*time.Millisecond); len(got) != 1 || got[0] != "OhMyTai didn't close properly last time. Recording resumed." {
		t.Fatalf("%q", got)
	}
	if st := h.Sup.Status(); st.Language != lang.EN || st.LanguageChoice != lang.System {
		t.Fatal(st.Language, st.LanguageChoice)
	}
	v := shows(t, h, "today in English", func(v tray.View) bool { return v.Today == "0 min" })
	if tray.Tooltip(v) != "OhMyTai · Recording · Today 0 min" || tray.MenuItems(v)[0].Text != "Open OhMyTai" {
		t.Fatal(tray.Tooltip(v), tray.MenuItems(v))
	}
	finish(t, w, h)
}

// A choice made in the window reaches the tray at once, without a restart,
// while recording and while paused, and is there again at the next start.
func TestLanguageSwitchReachesTheTray(t *testing.T) {
	dir := killedRun(t)
	w := launch(t, dir, true, english)
	h := <-w.host
	waitPhase(t, h, supervisor.Recording)
	<-w.spawns
	page := w.dial(ipc.RoleUI)
	feedSeconds(w, time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), 10)
	shows(t, h, "today in English", func(v tray.View) bool { return v.Today == "0 min" })
	before := h.Sup.Status()

	var got lang.State
	call(t, page, "language.set", map[string]string{"choice": "zh"}, &got)
	if got != (lang.State{Choice: lang.Chinese, Language: lang.ZH}) {
		t.Fatal(got)
	}
	v := shows(t, h, "Chinese", func(v tray.View) bool { return v.Language == lang.ZH })
	if tray.Tooltip(v) != "OhMyTai · 正在记录 · 今天 0 分钟" || v.Phase != supervisor.Recording {
		t.Fatal(tray.Tooltip(v))
	}
	st := h.Sup.Status()
	if st.CaptureRev != before.CaptureRev || st.SettingsRev != before.SettingsRev || st.Paused {
		t.Fatal("recording was touched", before, st)
	}
	// The same session goes on: what comes after is counted with what was.
	for i := 11; i <= 20; i++ { // the clock and the ticks of before, gone on
		tick := uint64(100000 + (i+1000)*1000)
		w.feed.in <- observe.Sample{At: time.Date(2026, 12, 1, 9, 0, i, 0, time.UTC), Tick: tick, Input: uint32(tick), App: "Editor"}
	}
	for deadline := time.Now().Add(5 * time.Second); len(w.feed.in) > 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)

	var paused supervisor.PauseResult
	call(t, page, "capture.setPaused", map[string]any{"paused": true, "baseRev": st.CaptureRev, "for": "tomorrow"}, &paused)
	v = shows(t, h, "the pause", func(v tray.View) bool { return v.Phase == supervisor.Paused && v.Resumes != "" })
	if tray.Label(v) != "已暂停，明天继续" {
		t.Fatal(tray.Label(v))
	}
	held := h.Sup.Status()
	call(t, page, "language.set", map[string]string{"choice": "en"}, &got)
	v = shows(t, h, "English again", func(v tray.View) bool { return v.Language == lang.EN && v.Resumes == "tomorrow" })
	if tray.Label(v) != "Paused until tomorrow" || tray.MenuItems(v)[1].Text != "Resume recording" {
		t.Fatal(tray.Label(v), tray.MenuItems(v))
	}
	if st = h.Sup.Status(); st.CaptureRev != held.CaptureRev || st.SettingsRev != held.SettingsRev || !st.Paused {
		t.Fatal("the pause was touched", held, st)
	}
	call(t, page, "language.set", map[string]string{"choice": "zh"}, &got)
	page.Close()
	h.Sup.Stop()
	if code := <-w.code; code != 0 {
		t.Fatal("exit", code)
	}
	if total := dayTotal(t, w.layout.DB, "2026-12-01"); total != 20 {
		t.Fatal("recorded", total)
	}
	if b, err := os.ReadFile(w.layout.Language); err != nil || string(b) != "{\"version\":1,\"language\":\"zh\"}\n" {
		t.Fatalf("%q %v", b, err)
	}
	// The preference file has nothing of it: an earlier version reads it.
	if kept, err := (&settings.Store{Path: w.layout.Settings}).Load(); err != nil || kept.Reset {
		t.Fatal(kept, err)
	}

	// The next run, on the same English Windows.
	w = launch(t, dir, false, english)
	h = <-w.host
	waitPhase(t, h, supervisor.Paused)
	v = shows(t, h, "the kept choice", func(v tray.View) bool { return v.Phase == supervisor.Paused && v.Resumes == "明天" })
	if v.Language != lang.ZH {
		t.Fatal(v.Language)
	}
	finish(t, w, h)
}
