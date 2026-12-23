package dayview_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
)

// Enumerate actual instants independently of the production ZoneBounds walk.
func clockBySecond(wall time.Time, loc *time.Location) ([]dayview.Segment, [24]int64) {
	var segments []dayview.Segment
	var hours [24]int64
	y, m, d := wall.Date()
	for sec := wall.Unix() - 86400; sec < wall.Unix()+2*86400; sec++ {
		local := time.Unix(sec, 0).In(loc)
		year, month, day := local.Date()
		if year != y || month != m || day != d {
			continue
		}
		hours[local.Hour()]++
		_, offset := local.Zone()
		last := len(segments) - 1
		if last < 0 || segments[last].End != sec || segments[last].Offset != offset {
			segments = append(segments, dayview.Segment{Start: sec, End: sec + 1, Offset: offset})
		} else {
			segments[last].End++
		}
	}
	return segments, hours
}

func checkClock(t *testing.T, day dayview.Day, loc *time.Location, want []dayview.Segment, hours [24]int64, active bool) {
	t.Helper()
	if !slices.Equal(day.Zone, want) {
		t.Fatalf("clock %+v, want %+v", day.Zone, want)
	}
	reason := activity.ReasonUnobserved
	if active {
		reason = activity.ReasonActive
	} else {
		hours = [24]int64{}
	}
	var total int64
	for _, seconds := range hours {
		total += seconds
	}
	r := day.Snapshot.Unified
	if r.TotalSeconds != total || r.HourlySeconds != hours {
		t.Fatal("hour buckets or daily total disagree with clock")
	}
	var details []activity.Detail
	var timeline []activity.Interval
	for i := 0; i < len(want); {
		start := time.Unix(want[i].Start, 0).In(loc)
		end := want[i].End
		i++
		// Only actual gaps separate observations with unchanged facts.
		for i < len(want) && want[i].Start == end {
			end = want[i].End
			i++
		}
		until := time.Unix(end, 0).In(loc)
		details = append(details, activity.Detail{Start: start, End: until, Reason: reason})
		if active {
			timeline = append(timeline, activity.Interval{Start: start, End: until, App: "Editor", Category: activity.Work})
		}
	}
	if !slices.Equal(day.Snapshot.Details, details) || !slices.Equal(r.Timeline, timeline) {
		t.Fatal("gap filled, discontinuous clock split incorrectly or endpoint used the preceding offset")
	}
	if len(day.Keys.Apps) != len(timeline) || len(day.Keys.Unified) != len(timeline) {
		t.Fatal("keys must follow the timeline")
	}
}

func TestZoneBySecond(t *testing.T) {
	dir := os.Getenv("OHMYTAI_DAYVIEW_DIR")
	if dir != "" {
		if !filepath.IsAbs(dir) {
			t.Fatal("dayview directory must be absolute")
		}
		dir = filepath.Join(dir, "zones")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ zone, date string }{
		{"America/New_York", "2026-03-08"}, {"America/New_York", "2026-11-01"},
		{"Australia/Lord_Howe", "2026-04-05"}, {"Australia/Lord_Howe", "2026-10-04"},
		{"America/St_Johns", "2010-11-06"}, {"America/St_Johns", "2010-11-07"},
		{"America/Sao_Paulo", "2018-11-03"}, {"America/Sao_Paulo", "2018-11-04"},
		{"Asia/Amman", "2021-10-29"},
		{"Europe/Lisbon", "1992-09-27"}, // WEST to CET, still UTC+01:00.
		{"America/New_York", "2025-03-09"}, {"America/Havana", "2025-03-09"},
		{"Pacific/Apia", "2011-12-29"}, {"Pacific/Apia", "2011-12-31"},
	} {
		t.Run(tc.zone+"/"+tc.date, func(t *testing.T) {
			loc := location(t, tc.zone)
			wall, err := time.Parse(time.DateOnly, tc.date)
			if err != nil {
				t.Fatal(err)
			}
			want, hours := clockBySecond(wall, loc)
			s := open(t, activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}}})
			empty := read(t, s, tc.date, loc)
			checkClock(t, empty, loc, want, hours, false)
			// Cover every possible instant with separate bounded observations.
			for _, delta := range []int{1, 0, -1} {
				start := wall.AddDate(0, 0, delta)
				if err := s.Record(t.Context(), activity.Event{Start: start, End: start.Add(24 * time.Hour), State: activity.Active, App: "Editor"}); err != nil {
					t.Fatal(err)
				}
			}
			full := read(t, s, tc.date, loc)
			checkClock(t, full, loc, want, hours, true)
			name := strings.ReplaceAll(tc.zone, "/", "-")
			writeZone(t, dir, name, full)
			writeZone(t, dir, "empty-"+name, empty)
		})
	}
	t.Run("same history in two locations", func(t *testing.T) {
		s := open(t, activity.Rules{Apps: map[string]activity.Rule{"Inkbird Lab": {Category: activity.Work}}})
		east := time.FixedZone("east", 8*3600)
		start := time.Date(2026, 12, 7, 23, 55, 0, 0, east)
		if err := s.Record(t.Context(), activity.Event{Start: start, End: start.Add(35 * time.Minute), App: "Inkbird Lab", State: activity.Active}); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			loc     *time.Location
			date    string
			seconds int64
		}{
			{time.UTC, "2026-12-07", 2100}, {time.UTC, "2026-12-08", 0},
			{east, "2026-12-07", 300}, {east, "2026-12-08", 1800},
		} {
			day := read(t, s, tc.date, tc.loc)
			if day.Snapshot.Unified.TotalSeconds != tc.seconds {
				t.Fatal("wrong local midnight split")
			}
			writeZone(t, dir, tc.loc.String(), day)
		}
	})
}

func writeZone(t *testing.T, dir, name string, day dayview.Day) {
	t.Helper()
	if dir == "" {
		return
	}
	data, err := json.MarshalIndent(day, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+"-"+day.Snapshot.Unified.Date+".json")
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestIntervalEndsAtTransition(t *testing.T) {
	loc := location(t, "America/New_York")
	change := time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC)
	s := open(t, activity.Rules{Apps: map[string]activity.Rule{"Editor": {}}})
	if err := s.Record(t.Context(), activity.Event{Start: change.Add(-time.Minute), End: change, App: "Editor", State: activity.Active}); err != nil {
		t.Fatal(err)
	}
	day := read(t, s, "2026-03-08", loc)
	end := change.In(loc)
	if day.Snapshot.Unified.Timeline[0].End != end || day.Snapshot.Details[1].End != end || end.Hour() != 3 ||
		day.Snapshot.Unified.HourlySeconds[1] != 60 || day.Zone[0].End != end.Unix() {
		t.Fatal("end instant must use the new offset without crediting any of its seconds")
	}
}
