package activity

import (
	"context"
	"math"

	"ohmytai/backend/activity/internal/daily"
	"ohmytai/backend/activity/internal/span"
)

// AppKey is what time is added up by: the stored name and category.
type AppKey struct {
	App      string
	Category Category
}

// TotalsFrom is where a pass over all history begins.
const TotalsFrom = int64(math.MinInt64)

// Totals adds to sums the counted seconds of a piece of all history, by stored
// app and category, as corrected, and returns where the next piece begins; done
// after the last one. Idle time is taken off as in a day, so over all pieces an
// app has what its days have together. Each piece is one read, so writes wait no
// longer than for it.
func (s *Store) Totals(ctx context.Context, from int64, rows int, sums map[AppKey]int64) (next int64, done bool, err error) {
	if rows <= 0 {
		return from, false, ErrEvent
	}
	for ; ; rows *= 2 {
		if err := ctx.Err(); err != nil {
			return from, false, err
		}
		if _, err := s.gate.enter(ctx, "read", nil); err != nil {
			return from, false, err
		}
		// Once admitted, the read settles before cancellation is honored.
		_, overlay := s.gate.shown()
		piece, err := s.gate.db.From(context.Background(), from, rows)
		s.gate.leave(unchanged, true)
		if err != nil {
			return from, false, publicError(err)
		}
		if err := ctx.Err(); err != nil {
			return from, false, err
		}
		last := len(piece) < rows
		reasons, err := daily.DefaultIdle.Settle(piece, last)
		if err != nil {
			return from, false, publicError(err)
		}
		if len(reasons) == 0 && !last {
			continue // one idle run fills the piece: take more of it
		}
		for i, reason := range reasons {
			if !reason.Counted() {
				continue
			}
			v := piece[i]
			daily.Corrected(overlay, v.Range(), v.Identity(), func(r span.Range, id span.Identity, used bool) {
				if used {
					sums[AppKey{id.App, Category(id.Category)}] += r.End - r.Start
				}
			})
		}
		if last {
			return from, true, nil
		}
		if n := len(reasons); n < len(piece) {
			return piece[n].Range().Start, false, nil
		}
		return piece[len(piece)-1].Range().Start + 1, false, nil
	}
}
