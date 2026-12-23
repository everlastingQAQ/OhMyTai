package daily

import (
	"time"

	"ohmytai/backend/activity/internal/span"
)

type Window struct {
	span.Range
	Offset int // seconds east of UTC throughout [Start, End)
}

// DayWindows uses the calendar fields of date, without converting it to loc.
// A date can be skipped, start after midnight or contain disjoint intervals
// when a clock turns back across midnight.
func DayWindows(date time.Time, loc *time.Location) []Window {
	y, m, d := date.Date()
	wall := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	// Bracket all UTC offsets in the time zone database.
	t := wall.Add(-24 * time.Hour).In(loc)
	limit := wall.Add(48 * time.Hour)
	var ranges []Window
	for t.Before(limit) {
		_, offset := t.Zone()
		_, next := t.ZoneBounds()
		// A zero end means the zone continues forever, even if t is
		// earlier than the zero instant.
		if next.IsZero() || !next.After(t) || next.After(limit) {
			next = limit
		}
		midnight := wall.Unix() - int64(offset)
		start, end := max(t.Unix(), midnight), min(next.Unix(), midnight+86400)
		if start < end {
			// A change of zone name alone does not change the wall clock.
			if i := len(ranges) - 1; i >= 0 && ranges[i].End == start && ranges[i].Offset == offset {
				ranges[i].End = end
			} else {
				ranges = append(ranges, Window{Range: span.Range{Start: start, End: end}, Offset: offset})
			}
		}
		t = next
	}
	return ranges
}

func bucket(hours *[24]int64, v Interval) {
	// Bucket by wall-clock label, including both passes through a repeated
	// hour. A zone transition may occur partway through an hour.
	for t := v.Start; t.Before(v.End); {
		next := t.Add(time.Hour - time.Duration(t.Minute())*time.Minute - time.Duration(t.Second())*time.Second)
		if _, change := t.ZoneBounds(); !change.IsZero() && change.After(t) && change.Before(next) {
			next = change
		}
		if v.End.Before(next) {
			next = v.End
		}
		hours[t.Hour()] += next.Unix() - t.Unix()
		t = next
	}
}
