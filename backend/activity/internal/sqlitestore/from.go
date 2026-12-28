package sqlitestore

import (
	"context"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

// From returns up to limit complete rows that start at or after from, in order.
// It serves a pass over all history in pieces: rows and the connection are
// released after each.
func (d *DB) From(ctx context.Context, from int64, limit int) ([]span.Span, error) {
	var a Attempt
	const q = `SELECT start_s, end_s, kind, stop_reason, app, domain, category
		FROM spans WHERE start_s >= ? ORDER BY start_s LIMIT ?`
	rows, err := d.db.QueryContext(ctx, q, from, limit)
	if err != nil {
		err = a.failure(ctx, err)
	} else {
		out := make([]span.Span, 0, min(limit, 1<<14))
		if err = scan(ctx, rows, record.ErrInvalidHistory, func(v span.Span) { out = append(out, v) }); err == nil {
			return out, nil
		}
		if rows.Err() != nil {
			err = a.failure(ctx, rows.Err())
		}
	}
	if a.Permanent() {
		return nil, ErrPermanent
	}
	return nil, err
}
