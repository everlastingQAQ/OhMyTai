package daily

import "ohmytai/backend/activity/internal/span"

// IdlePolicy is the length in seconds at which an idle run is deducted.
type IdlePolicy int64

const DefaultIdle IdlePolicy = 300

func (p IdlePolicy) evidence(windows []Window) span.Range {
	return span.Range{Start: windows[0].Start - int64(p), End: windows[len(windows)-1].End + int64(p)}
}

// ContinuesIdle is shared by live day resolution and restart at an
// adjacent anonymous detail. Silent observations keep the same idle clock.
func (r Reason) ContinuesIdle() bool {
	return r == ReasonShortIdle || r == ReasonDeductedIdle || r == ReasonBackground
}

func (p IdlePolicy) resolve(rows []span.Span) ([]Reason, error) {
	reasons := make([]Reason, len(rows))
	for i, v := range rows {
		switch v.Kind() {
		case span.Stop:
			reason, err := stopReason(v.Cause())
			if err != nil {
				return nil, err
			}
			reasons[i] = reason
		case span.Active:
			reasons[i] = ReasonActive
		case span.Video:
			reasons[i] = ReasonVideo
		case span.Idle:
			reasons[i] = ReasonShortIdle
		case span.Silent:
			reasons[i] = ReasonBackground
		default:
			return nil, span.ErrInvalid
		}
	}
	for i := 0; i < len(rows); {
		if !reasons[i].ContinuesIdle() {
			i++
			continue
		}
		j := i + 1
		for j < len(rows) && rows[j-1].Range().End == rows[j].Range().Start && reasons[j].ContinuesIdle() {
			j++
		}
		if rows[j-1].Range().End-rows[i].Range().Start >= int64(p) {
			for k := i; k < j; k++ {
				if reasons[k] == ReasonShortIdle {
					reasons[k] = ReasonDeductedIdle
				}
			}
		}
		i = j
	}
	return reasons, nil
}
