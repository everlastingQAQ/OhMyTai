package csvexport

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/lang"
)

// An app's total is split by its sites without changing what it adds up to, and
// its rows stay together.
func TestRowsByWebsite(t *testing.T) {
	at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	var view dayview.Day
	view.Snapshot.Unified.Date = "2026-03-01"
	seconds := func(n int) time.Duration { return time.Duration(n) * time.Second }
	for _, v := range []struct {
		app, site   string
		from, spent int
	}{{"Browser", "a.example", 0, 30}, {"Editor", "", 30, 100}, {"Browser", "=b.example", 130, 50}, {"Browser", "", 180, 40}, {"Browser", "a.example", 220, 5}} {
		view.Snapshot.Unified.Timeline = append(view.Snapshot.Unified.Timeline, activity.Interval{App: v.app, Domain: v.site, Start: at.Add(seconds(v.from)), End: at.Add(seconds(v.from + v.spent))})
	}
	view.Snapshot.AppsRanking = []activity.Usage{{Target: activity.Target{Name: "Browser"}, Seconds: 125}, {Target: activity.Target{Name: "Editor"}, Seconds: 100}}
	day := FromView(view, func(string, string) string { return "c" }, lang.ZH)
	if got := []string{day.Intervals[0].Site, day.Intervals[1].Site, day.Intervals[2].Site}; !reflect.DeepEqual(got, []string{"a.example", "", "=b.example"}) {
		t.Fatal(got)
	}
	path := filepath.Join(t.TempDir(), "a.csv")
	source := func(context.Context, string) (Day, error) { return day, nil }
	if err := Write(t.Context(), path, Request{Kind: Daily, From: "2026-03-01", To: "2026-03-01"}, source, nil); err != nil {
		t.Fatal(err)
	}
	want := "\ufeff日期,应用,分类,秒,时区,网站\r\n" +
		"2026-03-01,Browser,c,50,,'=b.example\r\n" +
		"2026-03-01,Browser,c,40,,\r\n" +
		"2026-03-01,Browser,c,35,,a.example\r\n" +
		"2026-03-01,Editor,c,100,,\r\n"
	if b, _ := os.ReadFile(path); string(b) != want {
		t.Fatalf("%q", b)
	}
}
