package dayview_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
	_ "time/tzdata"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
)

func ExampleReadDay() {
	store, err := activity.Open(":memory:", activity.Rules{})
	if err != nil {
		panic(err)
	}
	defer store.Close()
	loc := time.FixedZone("east", 8*3600)
	now := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	date, err := dayview.Today(now, loc)
	if err != nil {
		panic(err)
	}
	day, err := dayview.ReadDay(context.Background(), store, date, loc)
	if err != nil {
		panic(err)
	}
	data, err := json.Marshal(day)
	if err != nil {
		panic(err)
	}
	fmt.Println(date, day.Version, day.Zone[0].Offset, json.Valid(data))
	// Output: 2026-12-08 2 28800 true
}

func open(t *testing.T, rules activity.Rules) *activity.Store {
	t.Helper()
	s, err := activity.Open(":memory:", rules)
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

func read(t *testing.T, s *activity.Store, date string, loc *time.Location) dayview.Day {
	t.Helper()
	day, err := dayview.ReadDay(t.Context(), s, date, loc)
	if err != nil {
		t.Fatal(err)
	}
	if day.Version != 2 || day.Snapshot.Unified.Date != date || len(day.Zone) == 0 {
		t.Fatal("wrong version, date or missing clock")
	}
	if _, err := json.Marshal(day); err != nil {
		t.Fatal("day is not JSON encodable")
	}
	return day
}

func location(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestEmptyAndToday(t *testing.T) {
	s := open(t, activity.Rules{})
	instant := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	east := time.FixedZone("east", 8*3600)
	for _, tc := range []struct {
		now  time.Time
		loc  *time.Location
		want string
	}{
		{instant, east, "2026-12-08"}, {instant.Add(-time.Millisecond), east, "2026-12-07"},
		{instant.In(east), time.UTC, "2026-12-07"},
	} {
		today, err := dayview.Today(tc.now, tc.loc)
		if err != nil || today != tc.want {
			t.Fatalf("local date %q %v", today, err)
		}
		day := read(t, s, today, tc.loc)
		if day.Targets == nil || day.Keys.Unified == nil || day.Keys.Apps == nil ||
			len(day.Targets)+len(day.Keys.Unified)+len(day.Keys.Apps) != 0 ||
			len(day.Snapshot.Details) != 1 || day.Snapshot.Details[0].Reason != activity.ReasonUnobserved {
			t.Fatal("missing empty arrays or unobserved detail")
		}
	}
}

func TestDateAndStorageErrors(t *testing.T) {
	s := open(t, activity.Rules{})
	for _, tc := range []struct {
		date string
		loc  *time.Location
	}{
		{"2026-02-29", time.UTC}, {"2026-2-03", time.UTC}, {"private marker", time.UTC},
		{"2011-12-30", location(t, "Pacific/Apia")}, {"2026-01-01", nil},
		{"9999-12-31", time.UTC}, {"10000-01-01", time.UTC},
		{"2026-12-01", time.FixedZone("private", 24*3600)},
		{"2026-12-01", time.FixedZone("private", -1)},
		{"1900-01-01", location(t, "Africa/Monrovia")},
	} {
		if day, err := dayview.ReadDay(t.Context(), s, tc.date, tc.loc); err != dayview.ErrDate || !reflect.DeepEqual(day, dayview.Day{}) {
			t.Error("invalid or unrepresentable date returned data or a nonstandard error")
		}
	}
	for _, loc := range []*time.Location{nil, time.FixedZone("private", 61)} {
		if date, err := dayview.Today(time.Unix(0, 0), loc); err != dayview.ErrDate || date != "" {
			t.Error("unrepresentable today")
		}
	}
	read(t, s, "0001-01-01", time.FixedZone("east", 8*3600))
	read(t, s, "9999-12-30", time.UTC)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if day, err := dayview.ReadDay(ctx, s, "2026-12-01", time.UTC); err != context.Canceled || !reflect.DeepEqual(day, dayview.Day{}) {
		t.Fatal("cancellation")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for _, store := range []*activity.Store{nil, s} {
		if day, err := dayview.ReadDay(t.Context(), store, "2026-12-01", time.UTC); err != activity.ErrStorage || !reflect.DeepEqual(day, dayview.Day{}) {
			t.Fatal("unavailable store returned data")
		}
	}
}

func TestExclusiveEndOffset(t *testing.T) {
	// TZif v1 with one transition, two local time types and eight name bytes.
	step := func(at time.Time) *time.Location {
		t.Helper()
		data := make([]byte, 20)
		copy(data, "TZif")
		for _, n := range []uint32{0, 0, 0, 1, 2, 8, uint32(at.Unix())} {
			data = binary.BigEndian.AppendUint32(data, n)
		}
		data = append(data, 1, // switch to the second type
			0, 0, 0, 0, 0, 0, // UTC
			0, 0, 0, 1, 0, 4, // UTC plus one second
		)
		loc, err := time.LoadLocationFromTZData("step", append(data, "UTC\x00NEW\x00"...))
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	s := open(t, activity.Rules{})
	const date = "2026-12-07"
	end := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	now := end.Add(-time.Second)
	loc := step(end)
	if day, err := dayview.ReadDay(t.Context(), s, date, loc); err != dayview.ErrDate || !reflect.DeepEqual(day, dayview.Day{}) {
		t.Error("ReadDay accepted a lossy exclusive end or returned partial data")
	}
	if got, err := dayview.Today(now, loc); err != dayview.ErrDate || got != "" {
		t.Error("Today accepted a lossy exclusive end")
	}

	loc = step(end.Add(time.Second))
	if got, err := dayview.Today(now, loc); err != nil || got != date {
		t.Fatal("a change after the exclusive end affected Today")
	}
	want := []dayview.Segment{{Start: end.Unix() - 86400, End: end.Unix()}}
	checkClock(t, read(t, s, date, loc), loc, want, [24]int64{}, false)
}

func TestKeysInTimelineOrder(t *testing.T) {
	const a, b = "Ａpp", "𝐀pp"
	s := open(t, activity.Rules{
		Apps:    map[string]activity.Rule{a: {Category: activity.Work}, b: {Category: activity.Work}, "Hidden": {Policy: activity.Exclude}},
		Domains: map[string]activity.Rule{"learn.example": {Category: activity.Study}},
	})
	at := func(n int64) time.Time { return time.Unix(n, 0).UTC() }
	event := func(n int64, app, domain string) activity.Event {
		return activity.Event{Start: at(n), End: at(n + 600), State: activity.Active, App: app, Domain: domain}
	}
	// Delivery, timeline, full-day rank and tie order are all distinct.
	if err := s.Record(t.Context(), event(1200, b, "learn.example"), event(1800, "Hidden", ""), event(0, b, ""), event(600, a, "")); err != nil {
		t.Fatal(err)
	}
	day := read(t, s, "1970-01-01", time.UTC)
	want := []activity.Target{{Kind: "app", Name: a}, {Kind: "app", Name: b}, {Kind: "site", Name: "learn.example"}}
	if !slices.Equal(day.Targets, want) || !slices.Equal(day.Keys.Unified, []int{1, 0, 2}) || !slices.Equal(day.Keys.Apps, []int{1, 0, 1}) {
		t.Fatal("wrong source, unused identity or keys in delivery order")
	}
	if len(day.Snapshot.AppsRanking) != 2 || day.Snapshot.AppsRanking[0].Name != b || day.Snapshot.AppsRanking[0].Seconds != 1200 {
		t.Fatal("wrong unfiltered ranking")
	}
	var work [3]int64
	for i, v := range day.Snapshot.Unified.Timeline {
		if v.Category == activity.Work {
			work[day.Keys.Apps[i]] += v.End.Unix() - v.Start.Unix()
		}
	}
	if work != [3]int64{600, 600, 0} {
		t.Fatal("filter must yield a tie with the first target ahead")
	}
}
