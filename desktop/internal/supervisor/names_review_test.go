package supervisor

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/csvexport"
	"ohmytai/desktop/internal/lang"
)

// A current app and two old spellings of its name: each key is called one thing
// in the list, a day, a long period and the CSV, whichever others a view holds,
// no two are called the same, and a change on one is a change on it alone.
func TestOldSpellingsKeepOneNameEverywhere(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	// Each key has its own length of use, which tells it apart in every view.
	// The last one is a name that looks like a suffix was put after it.
	spent := map[string]time.Duration{"Editor": 100 * time.Second, "editor": 200 * time.Second, "EDITOR": 300 * time.Second, "editor 历史": 400 * time.Second}
	days := map[string][]string{
		"2026-12-01": {"editor"}, "2026-12-02": {"EDITOR"}, "2026-12-03": {"editor", "EDITOR", "Editor"}, "2026-12-04": {"editor 历史"},
	}
	// Names that differ by case are no two rules of one opening of the database.
	for key := range spent {
		var events []activity.Event
		for date, keys := range days {
			if i := slices.Index(keys, key); i >= 0 {
				at, _ := time.Parse(time.DateOnly, date)
				events = append(events, using(key, "", at.Add(time.Duration(10+i)*time.Hour), spent[key]))
			}
		}
		slices.SortFunc(events, func(a, b activity.Event) int { return a.Start.Compare(b.Start) })
		r.fill(activity.Rules{Apps: map[string]activity.Rule{key: {Category: activity.Work}}}, events...)
	}
	s := r.run(r.unhurried())
	r.waitPhase(Paused)
	defer func() { s.Stop(); r.waitResult(5 * time.Second) }()

	v, e := s.NamesRead(t.Context(), true)
	if e != nil {
		t.Fatal(e)
	}
	called := map[string]string{}
	for _, a := range v.Apps {
		called[a.Key] = a.Name
	}
	seen := map[string]string{}
	for key := range spent {
		if other, twice := seen[called[key]]; twice || called[key] == "" {
			t.Fatalf("%q and %q are both called %q", key, other, called[key])
		}
		seen[called[key]] = key
	}
	want := func(date string) (names []string) {
		for _, key := range days[date] {
			names = append(names, fmt.Sprint(called[key], " ", int(spent[key].Seconds())))
		}
		slices.Sort(names)
		return
	}
	long, e := s.ReadDays(t.Context(), "2026-12-01", "2026-12-04", 1)
	if e != nil {
		t.Fatal(e)
	}
	for _, d := range long.Days {
		sums := map[string]int64{}
		for u := range slices.Chunk(d.Uses, 4) {
			sums[long.Targets[u[0]].Name] += u[3]
		}
		var got []string
		for name, n := range sums {
			got = append(got, fmt.Sprint(name, " ", n))
		}
		if slices.Sort(got); !slices.Equal(got, want(d.Date)) {
			t.Errorf("long period, %s: %q, the list says %q", d.Date, got, want(d.Date))
		}
	}
	for date := range days {
		res, e := s.ReadDay(t.Context(), date, 1)
		if e != nil {
			t.Fatal(e)
		}
		var got []string
		for _, u := range res.Day.Snapshot.AppsRanking {
			got = append(got, fmt.Sprint(u.Name, " ", u.Seconds))
		}
		if slices.Sort(got); !slices.Equal(got, want(date)) {
			t.Errorf("day %s: %q, the list says %q", date, got, want(date))
		}
		read, set, err := s.Day(t.Context(), date)
		if err != nil {
			t.Fatal(err)
		}
		got = got[:0]
		for _, x := range csvexport.FromView(read, csvexport.Categories(set, lang.ZH), lang.ZH).Totals {
			got = append(got, fmt.Sprint(x.App, " ", x.Seconds))
		}
		if slices.Sort(got); !slices.Equal(got, want(date)) {
			t.Errorf("CSV, %s: %q, the list says %q", date, got, want(date))
		}
	}
}

// A change made against what has changed meanwhile is told so, also on the wire.
func TestNamesConflictCrossesTheWire(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	s := r.run(r.unhurried())
	r.waitPhase(Paused)
	defer func() { s.Stop(); r.waitResult(5 * time.Second) }()
	v, e := s.NamesRead(t.Context(), true)
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.local().NamesUpdate(v.Rev, v.NamesRev-1, NamesPatch{Categorize: &CategorizeNames{Keys: []string{"old one"}, Category: "Work"}})
	b, err := json.Marshal(e)
	if err != nil || !strings.Contains(string(b), `"code":"conflict"`) || !strings.Contains(string(b), fmt.Sprintf(`"namesRev":%d`, v.NamesRev)) {
		t.Fatal(string(b), err)
	}
}

// An old name with websites under it counts in the category chosen for it
// wherever it is shown, as an app with a row does.
func TestCategoryOfAnOldNameWithWebsites(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	r.fill(activity.Rules{Apps: map[string]activity.Rule{"old browser": {Category: activity.Other}}},
		using("old browser", "", at, time.Minute), using("old browser", "example.com", at.Add(time.Minute), time.Minute))
	s := r.run(r.unhurried())
	r.waitPhase(Paused)
	defer func() { s.Stop(); r.waitResult(5 * time.Second) }()
	v, e := s.NamesRead(t.Context(), true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := s.local().NamesUpdate(v.Rev, v.NamesRev, NamesPatch{Categorize: &CategorizeNames{Keys: []string{"old browser"}, Category: "Entertainment"}}); e != nil {
		t.Fatal(e)
	}
	res, e := s.ReadDay(t.Context(), "2026-12-01", 1)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range res.Day.Snapshot.Unified.Timeline {
		if p.Category != activity.Entertainment {
			t.Error("shown", p.Domain, p.Category)
		}
	}
	read, set, err := s.Day(t.Context(), "2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range csvexport.FromView(read, csvexport.Categories(set, lang.ZH), lang.ZH).Intervals {
		if x.Category != "娱乐" {
			t.Error("exported", x)
		}
	}
}
