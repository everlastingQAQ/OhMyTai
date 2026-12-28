package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/csvexport"
	"ohmytai/desktop/internal/dataops"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/settings"
)

// switchesAway changes the language as soon as an export has read its first
// day, as someone can while a long one is being written.
type switchesAway struct{ *Supervisor }

func (h switchesAway) DayIn(ctx context.Context, date string, l lang.Lang) (dayview.Day, settings.Settings, error) {
	defer h.SetLanguage(inChinese)
	return h.Supervisor.DayIn(ctx, date, l)
}

// The names made up for apps are in the headings' language to the end of the
// file, whatever the window is switched to meanwhile.
func TestAnExportKeepsTheLanguageItBeganIn(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, true)
	current := appid.Classic("editor.exe", "Synthetic", "Editor")
	st := &settings.Store{Path: filepath.Join(dir, "settings.json")}
	s, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	s.Settings.Apps = []settings.App{{ID: current.ID, Exe: current.Exe, Name: "Editor", Category: "Work", Policy: "Standard", Source: "catalog"}}
	s.Settings.Rev++
	if _, err := st.Save(s.Settings); err != nil {
		t.Fatal(err)
	}
	// Recorded before there was that row: an old app of the same name.
	store, err := activity.Open(filepath.Join(dir, "ohmytai.db"), activity.Rules{Apps: map[string]activity.Rule{"editor": {}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, day := range []string{"2026-11-29", "2026-11-30"} {
		at, _ := time.Parse(time.DateOnly, day)
		if err := store.Record(t.Context(), activity.Event{Start: at.Add(12 * time.Hour), End: at.Add(13 * time.Hour), App: "editor", State: activity.Active}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, dir, nil)
	r.run(r.deps())
	// Gone before the folder it writes into is removed.
	defer func() {
		r.sup.Stop()
		<-r.sup.Finished()
	}()
	r.waitPhase(Paused)
	r.sup.SetLanguage(inEnglish)

	jobs := &dataops.Service{Layout: paths.In(dir), Host: switchesAway{r.sup}, Zone: func() *time.Location { return time.UTC }, Now: time.Now, Language: r.sup.language}
	defer jobs.Close()
	out := filepath.Join(t.TempDir(), "days.csv")
	if _, ok := jobs.Export(out, csvexport.Request{Kind: csvexport.Daily, From: "2026-11-29", To: "2026-11-30"}); !ok {
		t.Fatal("not started")
	}
	for end := time.Now().Add(5 * time.Second); jobs.Status().State == dataops.Running; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still running")
		}
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(jobs.Status(), err)
	}
	if got := string(b); strings.Count(got, "editor - old") != 2 || strings.Contains(got, "历史") {
		t.Fatalf("%s", got)
	}
}
