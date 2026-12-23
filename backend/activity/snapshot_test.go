package activity_test

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	a "ohmytai/backend/activity"
)

var _ func(*a.Store, context.Context, time.Time) (a.DaySnapshot, error) = (*a.Store).ReadDay

// Compare the projections only while the database is quiescent. Separate
// public calls are free to observe different commits.
func snapshot(t *testing.T, s *a.Store, date time.Time, seconds, counted int64) a.DaySnapshot {
	t.Helper()
	got, err := s.ReadDay(t.Context(), date)
	if err != nil {
		t.Fatal(err)
	}
	unified := checkDay(t, s, date, a.Unified, counted)
	apps := checkDay(t, s, date, a.AppsOnly, counted)
	d := details(t, s, date, seconds, counted)
	if !reflect.DeepEqual(got, a.DaySnapshot{Unified: unified, AppsRanking: apps.Ranking, Details: d}) {
		t.Fatalf("snapshot disagrees with public projections: %+v", got)
	}
	return got
}

func TestReadDayLateEvidence(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	if reflect.TypeFor[a.DaySnapshot]().PkgPath() != "ohmytai/backend/activity" || reflect.TypeFor[a.Detail]().NumField() != 3 {
		t.Fatal("public snapshot or anonymous detail changed")
	}
	snapshot(t, s, morning, 86400, 0)
	idle := site(0, 299, "learn.example")
	idle.State = a.Idle
	record(t, s, idle)
	before := snapshot(t, s, morning, 86400, 299)
	record(t, s, event(299, 300, a.BackgroundAudio))
	after := snapshot(t, s, morning, 86400, 0)
	if before.Unified.TotalSeconds != 299 || before.Unified.Ranking[0].Name != "learn.example" || before.AppsRanking[0].Name != "Browser" ||
		before.Details[1].Reason != a.ReasonShortIdle || after.Details[1].Reason != a.ReasonDeductedIdle {
		t.Fatal("inconsistent snapshots")
	}
	after.Details[1].Reason = a.ReasonActive
	clear(after.Unified.CategorySeconds)
	snapshot(t, s, morning, 86400, 0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if v, err := s.ReadDay(ctx, morning); err != context.Canceled || !reflect.DeepEqual(v, a.DaySnapshot{}) {
		t.Fatalf("canceled request: %+v, %v", v, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if v, err := s.ReadDay(t.Context(), morning); err != a.ErrStorage || !reflect.DeepEqual(v, a.DaySnapshot{}) {
		t.Fatal("closed read returned a partial result")
	}
	if err := s.Record(t.Context(), idle, a.Event{}); err != a.ErrEvent {
		t.Fatal("invalid batch reached storage")
	}
}

func TestReadDayCivilTransitions(t *testing.T) {
	for _, tc := range []struct {
		zone       string
		y          int
		month      time.Month
		d, minutes int
		hour       int
		bucket     int64
	}{
		{"America/New_York", 2026, 3, 8, 1380, 2, 0},
		{"America/New_York", 2026, 11, 1, 1500, 1, 7200},
		{"Australia/Lord_Howe", 2026, 4, 5, 1470, 1, 5400},
		{"Australia/Lord_Howe", 2026, 10, 4, 1410, 2, 1800},
		{"America/Sao_Paulo", 2018, 11, 4, 1380, 0, 0},
		{"Asia/Amman", 2021, 10, 29, 1500, 0, 7200},
		{"America/St_Johns", 2010, 11, 6, 1499, 23, 7140},
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		date := time.Date(tc.y, tc.month, tc.d, 12, 0, 0, 0, loc)
		s := openStore(t, ":memory:", exampleRules())
		for _, offset := range []time.Duration{-24 * time.Hour, 0} {
			start := date.Add(offset)
			record(t, s, a.Event{Start: start, End: start.Add(24 * time.Hour), State: a.Active, App: "Browser", Domain: "learn.example"})
		}
		count := int64(tc.minutes * 60)
		got := snapshot(t, s, date, count, count)
		if got.Unified.HourlySeconds[tc.hour] != tc.bucket || !slices.Equal(got.AppsRanking, []a.Usage{{Target: a.Target{Kind: "app", Name: "Browser"}, Seconds: count}}) {
			t.Fatalf("%v: wrong bucket or app ranking: %+v", date, got)
		}
	}
}

func TestFirstCivilDayInFixedZones(t *testing.T) {
	for _, tc := range []struct {
		zone                         string
		offset, hour, minute, second int
		buckets                      [24]int64
	}{
		{"east", 8, 7, 59, 30, [24]int64{7: 30, 8: 30}},
		{"west", -5, 23, 0, 0, [24]int64{23: 60}},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			loc := time.FixedZone(tc.zone, tc.offset*3600)
			midnight := time.Date(1, 1, 1, 0, 0, 0, 0, loc)
			tomorrow := midnight.AddDate(0, 0, 1)
			s := openStore(t, ":memory:", exampleRules())
			minute := func(start time.Time) a.Event {
				return a.Event{Start: start, End: start.Add(time.Minute), State: a.Active, App: "Editor"}
			}
			record(t, s, minute(tomorrow.Add(time.Hour)))
			empty := snapshot(t, s, midnight, 86400, 0)
			if empty.Unified.HourlySeconds != ([24]int64{}) || !slices.Equal(empty.Details, []a.Detail{{Start: midnight, End: tomorrow, Reason: a.ReasonUnobserved}}) {
				t.Fatalf("wrong empty day: %+v", empty)
			}
			// The east interval straddles Go's zero instant. Its endpoints
			// are both valid. Midnight and hour boundaries stay in this zone.
			event := minute(time.Date(1, 1, 1, tc.hour, tc.minute, tc.second, 0, loc))
			record(t, s, event)
			got := snapshot(t, s, midnight, 86400, 60)
			if got.Unified.HourlySeconds != tc.buckets || !slices.Equal(got.Details, []a.Detail{
				{Start: midnight, End: event.Start, Reason: a.ReasonUnobserved},
				{Start: event.Start, End: event.End, Reason: a.ReasonActive},
				{Start: event.End, End: tomorrow, Reason: a.ReasonUnobserved},
			}) {
				t.Fatalf("wrong first day: %+v", got)
			}
		})
	}
}
