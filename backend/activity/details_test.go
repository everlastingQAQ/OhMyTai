package activity_test

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	a "ohmytai/backend/activity"
)

func details(t *testing.T, s *a.Store, date time.Time, daySeconds, counted int64) []a.Detail {
	t.Helper()
	got, err := s.DayDetails(t.Context(), date)
	if err != nil {
		t.Fatal(err)
	}
	var total, credited int64
	for i, d := range got {
		if !d.Start.Before(d.End) || (i > 0 && d.Start.Before(got[i-1].End)) ||
			d.Start.Format(time.DateOnly) != date.Format(time.DateOnly) || d.End.Add(-time.Second).Format(time.DateOnly) != date.Format(time.DateOnly) {
			t.Fatal("details overlap or lie outside the requested date")
		}
		n := d.End.Unix() - d.Start.Unix()
		total += n
		if d.Reason.Counted() {
			credited += n
		}
	}
	if total != daySeconds || credited != counted {
		t.Fatalf("detail seconds %d/%d, want %d/%d", credited, total, counted, daySeconds)
	}
	return got
}

func TestDateRollsBackAfterMidnight(t *testing.T) {
	loc, err := time.LoadLocation("America/St_Johns")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2010, 11, 7, 2, 31, 0, 0, time.UTC)
	s := openStore(t, ":memory:", exampleRules())
	record(t, s, a.Event{Start: start, End: start.Add(time.Minute), State: a.Active, App: "Editor"})
	sixth := time.Date(2010, 11, 6, 12, 0, 0, 0, loc)
	seventh := sixth.AddDate(0, 0, 1)
	r := checkDay(t, s, sixth, a.Unified, 60)
	if r.HourlySeconds[23] != 60 {
		t.Fatal("missing the repeated hour")
	}
	checkDay(t, s, seventh, a.Unified, 0)
	// Cover both sides of the change, including the minute that belongs to
	// the 7th between two parts of the 6th.
	record(t, s, a.Event{Start: start.Add(-90 * time.Second), End: start.Add(120 * time.Second), State: a.Active, App: "Editor"})
	if r := checkDay(t, s, sixth, a.AppsOnly, 150); len(r.Timeline) != 2 {
		t.Fatal("joined distinct dates")
	}
	checkDay(t, s, seventh, a.AppsOnly, 60)
	details(t, s, sixth, 86400+59*60, 150)
	details(t, s, seventh, 86400+60, 60)
}

func TestExcludedForegroundAndAnonymousBackground(t *testing.T) {
	for _, byDomain := range []bool{false, true} {
		for _, state := range []a.State{a.Active, a.Idle, a.ForegroundVideo, a.BackgroundAudio, a.UnattendedAI} {
			rules := exampleRules()
			rules.Apps["Excluded"] = a.Rule{Policy: a.Exclude}
			rules.Domains["private.example"] = a.Rule{Policy: a.Exclude}
			s := openStore(t, ":memory:", rules)
			v := event(299, 300, state)
			v.App = "Excluded"
			if byDomain {
				v.App = "Browser"
				v.Domain = "child.private.example"
			}
			record(t, s, event(0, 299, a.Idle), v)
			want := int64(299)
			before, after := a.ReasonShortIdle, a.ReasonExcluded
			if state == a.BackgroundAudio || state == a.UnattendedAI {
				want = 0
				before, after = a.ReasonDeductedIdle, a.ReasonBackground
			}
			checkDay(t, s, morning, a.Unified, want)
			got := details(t, s, morning, 86400, want)
			if len(got) != 4 || got[1].Reason != before || got[2].Reason != after {
				t.Fatalf("wrong exclusion semantics, byDomain=%v state=%d", byDomain, state)
			}
		}
	}
}

func TestDetailsDoNotChangeTheEffectiveTimeline(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	empty := details(t, s, morning, 86400, 0)
	if len(empty) != 1 || empty[0].Reason != a.ReasonUnobserved {
		t.Fatal("empty day gained observations")
	}
	record(t, s, event(0, 20, a.Active), event(20, 40, a.Idle), event(40, 60, a.ForegroundVideo),
		event(61, 361, a.Idle), event(361, 400, a.Unknown))
	r := checkDay(t, s, morning, a.Unified, 60)
	if len(r.Timeline) != 1 || !r.Timeline[0].Start.Equal(at(0)) || !r.Timeline[0].End.Equal(at(60)) {
		t.Fatal("effective timeline was split or extended")
	}
	want := []a.Detail{
		{at(-9 * 3600), at(0), a.ReasonUnobserved},
		{at(0), at(20), a.ReasonActive},
		{at(20), at(40), a.ReasonShortIdle},
		{at(40), at(60), a.ReasonVideo},
		{at(60), at(61), a.ReasonUnobserved},
		{at(61), at(361), a.ReasonDeductedIdle},
		{at(361), at(400), a.ReasonUnknown},
		{at(400), at(15 * 3600), a.ReasonUnobserved},
	}
	if !slices.Equal(details(t, s, morning, 86400, 60), want) {
		t.Fatal("lost reason or invented time")
	}
	// The gap can be filled. An explicit unknown cannot.
	record(t, s, event(60, 61, a.Active), event(361, 400, a.Active))
	checkDay(t, s, morning, a.Unified, 61)
}

func TestStopReasonsOrderReplayRestart(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "reasons.sqlite")
		rules := exampleRules()
		rules.Domains["private.example"] = a.Rule{Policy: a.Exclude}
		s := openStore(t, path, rules)
		lock, pause := event(0, 180, a.Locked), event(60, 120, a.Paused)
		if reverse {
			lock, pause = pause, lock
		}
		record(t, s, lock)
		record(t, s, pause)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = openStore(t, path, rules)
		want := []a.Detail{
			{at(-9 * 3600), at(0), a.ReasonUnobserved},
			{at(0), at(60), a.ReasonLocked},
			{at(60), at(120), a.ReasonPaused},
			{at(120), at(180), a.ReasonLocked},
			{at(180), at(15 * 3600), a.ReasonUnobserved},
		}
		if !slices.Equal(details(t, s, morning, 86400, 0), want) {
			t.Fatal("lock and pause lost on restart")
		}
		events := []a.Event{event(-10, 190, a.Unknown), event(20, 160, a.Sleeping), site(40, 140, "private.example"), lock, pause, site(0, 180, "masked.example")}
		if reverse {
			slices.Reverse(events)
		}
		for _, v := range events {
			record(t, s, v)
		}
		record(t, s, events...)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = openStore(t, path, rules)
		want = []a.Detail{
			{at(-9 * 3600), at(-10), a.ReasonUnobserved},
			{at(-10), at(0), a.ReasonUnknown},
			{at(0), at(20), a.ReasonLocked},
			{at(20), at(40), a.ReasonSleeping},
			{at(40), at(60), a.ReasonExcluded},
			{at(60), at(120), a.ReasonPaused},
			{at(120), at(140), a.ReasonExcluded},
			{at(140), at(160), a.ReasonSleeping},
			{at(160), at(180), a.ReasonLocked},
			{at(180), at(190), a.ReasonUnknown},
			{at(190), at(15 * 3600), a.ReasonUnobserved},
		}
		if !slices.Equal(details(t, s, morning, 86400, 0), want) {
			t.Fatal("stop reasons changed with order or replay")
		}
		checkDay(t, s, morning, a.Unified, 0)
	}
}
