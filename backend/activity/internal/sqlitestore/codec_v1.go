package sqlitestore

import (
	"slices"
	"time"

	"ohmytai/backend/activity/internal/span"
)

// Both the e4 upgrade and v1 use this frozen vocabulary. A stop with
// reason zero is historical. Other kinds reserve zero for an absent cause.
var kindsV1 = [...]span.Kind{0: span.Silent, 1: span.Idle, 2: span.Video, 3: span.Active, 4: span.Stop}
var causesV1 = [...]span.StopCause{0: span.LegacyStop, 1: span.Unknown, 2: span.Locked, 3: span.Sleeping, 4: span.Excluded, 5: span.Paused}
var categoriesV1 = [...]span.Category{"other", "work", "study", "communication", "entertainment"}

// Also bounds the indexed lookback. Keep independent of future event limits.
const maxSecondsV1 = 86400

type rowV1 struct {
	start, end   int64
	kind, reason int
	id           span.Identity
}

// A short, increasing Unix interval can cross the signed limit of Go's
// internal seconds since year 1. Both clocks must describe the same interval.
func validTimeV1(r span.Range) bool {
	if !r.Valid() || uint64(r.End)-uint64(r.Start) > maxSecondsV1 {
		return false
	}
	start, end := time.Unix(r.Start, 0), time.Unix(r.End, 0)
	return !start.IsZero() && !end.IsZero() && start.Before(end) &&
		end.Sub(start) == time.Duration(r.End-r.Start)*time.Second
}

func (r rowV1) decode() (span.Span, error) {
	bounds := span.Range{Start: r.start, End: r.end}
	if !validTimeV1(bounds) ||
		r.kind < 0 || r.kind >= len(kindsV1) || r.reason < 0 || r.reason >= len(causesV1) {
		return span.Span{}, ErrIncompatible
	}
	kind := kindsV1[r.kind]
	if kind != span.Stop && r.reason != 0 {
		return span.Span{}, ErrIncompatible
	}
	switch kind {
	case span.Stop, span.Silent:
		if r.id != (span.Identity{}) {
			return span.Span{}, ErrIncompatible
		}
		if kind == span.Stop {
			return span.Stopped(bounds, causesV1[r.reason])
		}
		return span.Background(bounds)
	default:
		if !slices.Contains(categoriesV1[:], r.id.Category) || span.NameBytes(r.id.App) > 96 {
			return span.Span{}, ErrIncompatible
		}
		if v, err := span.Foreground(bounds, kind, r.id); err == nil {
			return v, nil
		}
		return span.Span{}, ErrIncompatible
	}
}

func encodeV1(v span.Span) (rowV1, error) {
	r := rowV1{start: v.Range().Start, end: v.Range().End, kind: slices.Index(kindsV1[:], v.Kind()), id: v.Identity()}
	if v.Kind() == span.Stop {
		r.reason = slices.Index(causesV1[:], v.Cause())
	}
	if decoded, err := r.decode(); err != nil || decoded != v {
		return rowV1{}, ErrIncompatible
	}
	return r, nil
}
