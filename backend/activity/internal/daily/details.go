package daily

import (
	"time"

	"ohmytai/backend/activity/internal/span"
)

// Reason describes a local time interval, without any identifying fields.
type Reason uint8

const (
	// Stable public stop reasons.
	ReasonLegacyStop Reason = 0 // e4a31c9 did not distinguish stop causes.
	ReasonUnknown    Reason = 1 // Explicit observation of unknown foreground.
	ReasonLocked     Reason = 2
	ReasonSleeping   Reason = 3
	ReasonExcluded   Reason = 4
	ReasonPaused     Reason = 5

	// Derived only at query time.
	ReasonActive       Reason = 6
	ReasonVideo        Reason = 7
	ReasonShortIdle    Reason = 8
	ReasonDeductedIdle Reason = 9
	ReasonBackground   Reason = 10 // Includes anonymous InputOnly suppression.
	ReasonUnobserved   Reason = 11
)

// Counted reports whether the interval contributes to Day.
func (r Reason) Counted() bool {
	return r == ReasonActive || r == ReasonVideo || r == ReasonShortIdle
}

func stopReason(c span.StopCause) (Reason, error) {
	switch c {
	case span.LegacyStop:
		return ReasonLegacyStop, nil
	case span.Unknown:
		return ReasonUnknown, nil
	case span.Locked:
		return ReasonLocked, nil
	case span.Sleeping:
		return ReasonSleeping, nil
	case span.Excluded:
		return ReasonExcluded, nil
	case span.Paused:
		return ReasonPaused, nil
	}
	return 0, span.ErrInvalid
}

type Detail struct {
	Start, End time.Time
	Reason     Reason
}

// Details coalesces by reason alone, even across identity changes.
func (s Snapshot) Details() []Detail {
	var out []Detail
	for _, p := range s.parts {
		start := time.Unix(p.Start, 0).In(s.date.Location())
		end := time.Unix(p.End, 0).In(s.date.Location())
		if i := len(out) - 1; i >= 0 && out[i].Reason == p.reason && out[i].End.Equal(start) {
			out[i].End = end
			continue
		}
		out = append(out, Detail{Start: start, End: end, Reason: p.reason})
	}
	return out
}
