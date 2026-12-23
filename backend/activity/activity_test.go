package activity_test

import (
	"maps"
	"slices"
	"testing"
	"time"
	_ "time/tzdata"

	a "ohmytai/backend/activity"
)

var morning = time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))

func exampleRules() a.Rules {
	return a.Rules{
		Apps: map[string]a.Rule{
			"Editor":  {Category: a.Work},
			"Browser": {},
		},
		Domains: map[string]a.Rule{
			"learn.example": {Category: a.Study},
			"video.example": {Category: a.Entertainment},
		},
	}
}

func openStore(t *testing.T, path string, rules a.Rules) *a.Store {
	t.Helper()
	s, err := a.Open(path, rules)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func at(seconds int) time.Time {
	return morning.Add(time.Duration(seconds) * time.Second)
}

func event(from, to int, state a.State) a.Event {
	return a.Event{Start: at(from), End: at(to), State: state, App: "Editor"}
}

func site(from, to int, domain string) a.Event {
	return a.Event{Start: at(from), End: at(to), State: a.Active, App: "Browser", Domain: domain}
}

func record(t *testing.T, s *a.Store, events ...a.Event) {
	t.Helper()
	if err := s.Record(t.Context(), events...); err != nil {
		t.Fatal(err)
	}
}

// Every view must account for each counted second exactly once.
func checkDay(t *testing.T, s *a.Store, day time.Time, view a.View, want int64) a.Report {
	t.Helper()
	r, err := s.Day(t.Context(), day, view)
	if err != nil {
		t.Fatal(err)
	}
	if r.Date != day.Format(time.DateOnly) || r.TotalSeconds != want {
		t.Fatalf("got %s, %d seconds, want %s, %d", r.Date, r.TotalSeconds, day.Format(time.DateOnly), want)
	}
	var hourly, categories, timeline, ranked int64
	for _, n := range r.HourlySeconds {
		hourly += n
	}
	for _, n := range r.CategorySeconds {
		categories += n
	}
	for i, v := range r.Timeline {
		if !v.Start.Before(v.End) || i > 0 && v.Start.Before(r.Timeline[i-1].End) ||
			v.Start.Format(time.DateOnly) != r.Date || v.End.Add(-time.Second).Format(time.DateOnly) != r.Date {
			t.Fatal("invalid, overlapping, or unclipped timeline")
		}
		timeline += v.End.Unix() - v.Start.Unix()
	}
	for _, row := range r.Ranking {
		ranked += row.Seconds
	}
	if hourly != want || categories != want || timeline != want || ranked != want {
		t.Fatalf("want %d, got hours=%d categories=%d timeline=%d ranking=%d", want, hourly, categories, timeline, ranked)
	}
	return r
}

func TestForegroundVideoAndLock(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	movie := site(20*60, 50*60, "video.example")
	movie.State, movie.Muted = a.ForegroundVideo, true
	record(t, s, event(0, 20*60, a.Active), movie, event(50*60, 60*60, a.Locked))
	r := checkDay(t, s, morning, a.Unified, 50*60)
	if !maps.Equal(r.CategorySeconds, map[a.Category]int64{a.Work: 20 * 60, a.Entertainment: 30 * 60}) {
		t.Fatal("wrong category totals")
	}
}

func TestIdleAcrossObservations(t *testing.T) {
	for _, tc := range []struct {
		name     string
		duration int
		kept     int64
	}{
		{"four minutes", 240, 240},
		{"one second short", 299, 299},
		{"threshold", 300, 0},
		{"eight minutes", 480, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openStore(t, ":memory:", exampleRules())
			record(t, s, event(-60, 0, a.Active), event(0, 180, a.Idle))
			checkDay(t, s, morning, a.Unified, 240)
			b := site(180, tc.duration, "learn.example")
			b.State = a.Idle
			record(t, s, b, b, event(tc.duration, tc.duration+60, a.Active))
			checkDay(t, s, morning, a.Unified, 120+tc.kept)
		})
	}
}

func TestBackgroundNeverAddsTimeOrResetsIdle(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	record(t, s, event(0, 120, a.Idle), event(120, 150, a.BackgroundAudio),
		event(150, 180, a.UnattendedAI), event(180, 300, a.Idle))
	checkDay(t, s, morning, a.Unified, 0)
	record(t, s, event(300, 360, a.Active), event(360, 370, a.BackgroundAudio), event(370, 380, a.UnattendedAI))
	checkDay(t, s, morning, a.Unified, 60)
	// Independent evidence of interaction breaks the earlier idle run.
	record(t, s, event(120, 180, a.ForegroundVideo))
	checkDay(t, s, morning, a.Unified, 360)
}

func TestStopsAndMissingObservations(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	record(t, s, event(0, 300, a.Active), event(500, 560, a.Active))
	for i, state := range []a.State{a.Locked, a.Sleeping, a.Paused, a.Unknown} {
		record(t, s, event(60+i*60, 120+i*60, state))
	}
	record(t, s, event(0, 300, a.Active)) // late replay cannot reopen a blocked range
	r := checkDay(t, s, morning, a.Unified, 120)
	if !slices.Equal(r.Timeline, []a.Interval{
		{Start: at(0), End: at(60), App: "Editor", Category: a.Work},
		{Start: at(500), End: at(560), App: "Editor", Category: a.Work},
	}) {
		t.Fatal("counted across a stop or gap")
	}
}

func TestBrowserRankings(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	// The app-level observation covers the whole hour on a second screen.
	browser := site(0, 60*60, "")
	first := site(0, 40*60, "LEARN.Example.")
	b := site(40*60, 55*60, "video.example")
	record(t, s, browser)
	record(t, s, b, first, browser, first)
	unified := checkDay(t, s, morning, a.Unified, 3600)
	if !slices.Equal(unified.Ranking, []a.Usage{
		{a.Target{"site", "learn.example"}, 2400},
		{a.Target{"site", "video.example"}, 900},
		{a.Target{"app", "Browser"}, 300},
	}) || !maps.Equal(unified.CategorySeconds, map[a.Category]int64{a.Study: 2400, a.Entertainment: 900, a.Other: 300}) {
		t.Fatal("incorrect site attribution or fallback")
	}
	apps := checkDay(t, s, morning, a.AppsOnly, 3600)
	if !slices.Equal(apps.Ranking, []a.Usage{{a.Target{"app", "Browser"}, 3600}}) ||
		!slices.Equal(apps.Timeline, unified.Timeline) || len(apps.Timeline) != 3 {
		t.Fatal("incorrect application rollup")
	}
}

func TestSiteAcrossBrowsersAndLocalHours(t *testing.T) {
	rules := exampleRules()
	rules.Apps["Second"] = a.Rule{}
	s := openStore(t, ":memory:", rules)
	second := site(3600, 3900, "learn.example")
	second.App = "Second"
	record(t, s, site(3300, 3600, "learn.example"), second, event(3900, 4500, a.Active))
	r := checkDay(t, s, morning, a.Unified, 1200)
	if !slices.Equal(r.Ranking, []a.Usage{{a.Target{"app", "Editor"}, 600}, {a.Target{"site", "learn.example"}, 600}}) ||
		r.HourlySeconds[9] != 300 || r.HourlySeconds[10] != 900 {
		t.Fatal("incorrect app/site tie-break, site merge, or hourly split")
	}
	apps := checkDay(t, s, morning, a.AppsOnly, 1200)
	if !slices.Equal(apps.Ranking, []a.Usage{
		{a.Target{"app", "Editor"}, 600}, {a.Target{"app", "Browser"}, 300}, {a.Target{"app", "Second"}, 300},
	}) {
		t.Fatal("incorrect per-browser attribution")
	}
}

func TestIdleIsBrokenByGapsAndStops(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	record(t, s, event(0, 240, a.Idle), event(241, 481, a.Idle), event(481, 482, a.Paused), event(482, 722, a.Idle))
	checkDay(t, s, morning, a.Unified, 720)
	record(t, s, event(240, 241, a.Idle))
	checkDay(t, s, morning, a.Unified, 240)
}

func TestLocalMidnightAndEmptyDay(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	midnight := morning.Add(15 * time.Hour)
	record(t, s, a.Event{Start: midnight.Add(-5 * time.Minute).UTC(), End: midnight.Add(10 * time.Minute).UTC(),
		App: "Editor", State: a.Active})
	prev := checkDay(t, s, morning, a.Unified, 5*60)
	next := checkDay(t, s, midnight, a.Unified, 10*60)
	if prev.HourlySeconds[23] != 300 || next.HourlySeconds[0] != 600 {
		t.Fatal("incorrect local hour attribution")
	}
	empty := checkDay(t, s, midnight.AddDate(0, 0, 1), a.Unified, 0)
	if len(empty.Timeline)+len(empty.Ranking)+len(empty.CategorySeconds) != 0 {
		t.Fatal("empty day has details")
	}
}

func TestDaylightSavingHours(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		day             time.Time
		hours, one, two int64
	}{
		{time.Date(2026, 3, 8, 0, 0, 0, 0, loc), 23, 3600, 0},
		{time.Date(2026, 11, 1, 0, 0, 0, 0, loc), 25, 7200, 3600},
	} {
		s := openStore(t, ":memory:", exampleRules())
		mid := tc.day.Add(12 * time.Hour)
		record(t, s,
			a.Event{Start: tc.day, End: mid, App: "Editor", State: a.Active},
			a.Event{Start: mid, End: tc.day.AddDate(0, 0, 1), App: "Editor", State: a.Active})
		r := checkDay(t, s, tc.day, a.Unified, tc.hours*3600)
		if r.HourlySeconds[1] != tc.one || r.HourlySeconds[2] != tc.two || len(r.Timeline) != 1 {
			t.Fatal("wrong daylight saving time buckets")
		}
	}
}

// Brazil advanced clocks directly from 23:59:59 on the 3rd to 01:00 on
// the 4th. time.Date alone can map the missing midnight to the previous day.
func TestMissingLocalMidnight(t *testing.T) {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	s := openStore(t, ":memory:", exampleRules())
	from := time.Date(2018, 11, 3, 23, 55, 0, 0, loc)
	to := from.Add(15 * time.Minute)
	record(t, s, a.Event{Start: from, End: to, State: a.Active, App: "Editor"})
	checkDay(t, s, from, a.Unified, 300)
	next := checkDay(t, s, to, a.Unified, 600)
	if next.HourlySeconds[1] != 600 {
		t.Fatal("misattributed time across skipped midnight")
	}
}

func TestRepeatedLocalMidnight(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Amman")
	if err != nil {
		t.Fatal(err)
	}
	s := openStore(t, ":memory:", exampleRules())
	from := time.Date(2021, 10, 28, 23, 55, 0, 0, loc)
	to := from.Add(125 * time.Minute)
	record(t, s, a.Event{Start: from, End: to, State: a.Active, App: "Editor"})
	checkDay(t, s, from, a.Unified, 300)
	next := checkDay(t, s, to, a.Unified, 7200)
	if next.HourlySeconds[0] != 7200 {
		t.Fatal("missed a repeated midnight")
	}
}
