package activity

import (
	"context"
	"time"

	"ohmytai/backend/activity/internal/daily"
)

// Reason describes a local time interval, without any identifying fields.
type Reason uint8

const (
	// Stable public stop reasons.
	ReasonLegacyStop Reason = Reason(daily.ReasonLegacyStop) // e4a31c9 did not distinguish stop causes.
	ReasonUnknown    Reason = Reason(daily.ReasonUnknown)    // Explicit observation of unknown foreground.
	ReasonLocked     Reason = Reason(daily.ReasonLocked)
	ReasonSleeping   Reason = Reason(daily.ReasonSleeping)
	ReasonExcluded   Reason = Reason(daily.ReasonExcluded)
	ReasonPaused     Reason = Reason(daily.ReasonPaused)

	// Derived only at query time.
	ReasonActive       Reason = Reason(daily.ReasonActive)
	ReasonVideo        Reason = Reason(daily.ReasonVideo)
	ReasonShortIdle    Reason = Reason(daily.ReasonShortIdle)
	ReasonDeductedIdle Reason = Reason(daily.ReasonDeductedIdle)
	ReasonBackground   Reason = Reason(daily.ReasonBackground) // Includes anonymous InputOnly suppression.
	ReasonUnobserved   Reason = Reason(daily.ReasonUnobserved)
)

// Counted reports whether the interval contributes to Day.
func (r Reason) Counted() bool {
	return daily.Reason(r).Counted()
}

// ContinuesIdle reports whether a touching observation can extend the same
// idle run. An anonymous background interval continues it without counting.
func (r Reason) ContinuesIdle() bool {
	return daily.Reason(r).ContinuesIdle()
}

type Detail struct {
	Start, End time.Time
	Reason     Reason
}

// DayDetails covers the requested civil day, including unobserved gaps. Gaps
// are computed from the query bounds and are neither persisted nor credited.
func (s *Store) DayDetails(ctx context.Context, date time.Time) ([]Detail, error) {
	day, err := daily.Load(ctx, s.db, date, daily.DefaultIdle)
	if err != nil {
		return nil, publicError(err)
	}
	details := publicDetails(day.Details())
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return details, nil
}

func publicDetails(values []daily.Detail) []Detail {
	if values == nil {
		return nil
	}
	out := make([]Detail, len(values))
	for i, v := range values {
		out[i] = Detail{Start: v.Start, End: v.End, Reason: Reason(v.Reason)}
	}
	return out
}
