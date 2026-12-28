// Package daily reads and resolves a single civil day before projecting views.
package daily

import (
	"context"
	"time"

	"ohmytai/backend/activity/internal/span"
)

// Reader supplies complete intersecting rows, disjoint and ordered by start.
type Reader interface {
	Intersect(context.Context, span.Range) ([]span.Span, error)
}

// Snapshot owns resolved portions of one day, independent of the reader.
type Snapshot struct {
	date  time.Time
	parts []portion
	taken []removed // by corrections, so that it can still be said whose it was
}

// A gap is a result only. Non-counted portions retain no identity.
type portion struct {
	span.Range
	reason Reason
	id     span.Identity
}

// Load makes one read including both margins and any intervening date.
// Idle runs must be resolved before clipping to local windows.
func Load(ctx context.Context, r Reader, date time.Time, idle IdlePolicy) (Snapshot, error) {
	windows := DayWindows(date, date.Location())
	day := Snapshot{date: date}
	if len(windows) == 0 {
		return day, nil
	}
	if idle <= 0 {
		return Snapshot{}, span.ErrInvalid
	}
	rows, err := r.Intersect(ctx, idle.evidence(windows))
	if err != nil {
		return Snapshot{}, err
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	reasons, err := idle.resolve(rows)
	if err != nil {
		return Snapshot{}, err
	}
	day.parts = make([]portion, 0, len(rows)+1)
	for _, w := range windows {
		cursor := w.Start
		for i, v := range rows {
			part, ok := v.Clip(w.Range)
			if !ok {
				continue
			}
			bounds := part.Range()
			if cursor < bounds.Start {
				day.gap(cursor, bounds.Start)
			}
			p := portion{Range: bounds, reason: reasons[i]}
			if p.reason.Counted() {
				p.id = part.Identity()
			}
			day.parts = append(day.parts, p)
			cursor = bounds.End
		}
		if cursor < w.End {
			day.gap(cursor, w.End)
		}
	}
	return day, nil
}

func (s *Snapshot) gap(start, end int64) {
	s.parts = append(s.parts, portion{Range: span.Range{Start: start, End: end}, reason: ReasonUnobserved})
}
