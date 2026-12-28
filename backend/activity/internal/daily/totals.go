package daily

import "ohmytai/backend/activity/internal/span"

// Settle prepares a piece of all history for adding up: rows are complete,
// ordered and follow the piece before. It tells how many of them can be
// judged now, and why each of those does or does not count, by the rules of a
// day. Unless the piece is the last, an idle run at its end may go on in the
// next one, which must then begin with it.
func (p IdlePolicy) Settle(rows []span.Span, last bool) ([]Reason, error) {
	reasons, err := p.resolve(rows)
	if err != nil {
		return nil, err
	}
	n := len(rows)
	if last {
		return reasons, nil
	}
	// Back to where the idle run at the end begins.
	for n > 0 && reasons[n-1].ContinuesIdle() && (n == len(rows) || rows[n-1].Range().End == rows[n].Range().Start) {
		n--
	}
	return reasons[:n], nil
}
