package sqlitestore

import (
	"context"
	"database/sql"
	"math"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

// Intersect returns complete rows in one ordered SELECT. Rows and the
// connection are released before the caller starts resolving a day.
func (d *DB) Intersect(ctx context.Context, r span.Range) ([]span.Span, error) {
	var a Attempt
	rows, err := readRows(ctx, d.db, r, math.MinInt64, &a)
	if a.Permanent() {
		return nil, ErrPermanent
	}
	return rows, err
}

// EarliestForeground returns the earliest start_s among foreground spans
// (kind IN (1, 2, 3): Idle, Video, Active), ignoring anonymous Silent (0)
// and Stop (4) rows so non-usage records do not pull the earliest date back.
// Because start_s is the INTEGER PRIMARY KEY, ORDER BY start_s ASC LIMIT 1
// walks the primary B-tree from its left edge and stops at the first matching
// row without a full table scan. Returns (0, false, nil) when none exist.
func (d *DB) EarliestForeground(ctx context.Context) (int64, bool, error) {
	var a Attempt
	const q = `SELECT start_s, end_s, kind, stop_reason, app, domain, category
		FROM spans WHERE kind IN (1, 2, 3) ORDER BY start_s ASC LIMIT 1`
	rows, err := d.db.QueryContext(ctx, q)
	if err != nil {
		err = a.failure(ctx, err)
		if a.Permanent() {
			return 0, false, ErrPermanent
		}
		return 0, false, err
	}
	var start int64
	var ok bool
	if err := scan(ctx, rows, record.ErrInvalidHistory, func(v span.Span) {
		start = v.Range().Start
		ok = true
	}); err != nil {
		if rows.Err() != nil {
			err = a.failure(ctx, rows.Err())
			if a.Permanent() {
				return 0, false, ErrPermanent
			}
			return 0, false, err
		}
		return 0, false, err
	}
	return start, ok, nil
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// In a valid timeline the last start before each edge determines the
// full extent of the first and last intersecting rows. Search one v1
// lifetime before the left row for overlaps, including the predecessor
// at that limit to catch an overlong row. Keep every intervening start:
// any extra row overlaps a source and must be rejected before splitting.
const intersectionSQL = `WITH edge(lo) AS (
	SELECT COALESCE((SELECT CASE WHEN end_s > ?1 THEN start_s END
		FROM spans WHERE start_s < ?1 ORDER BY start_s DESC LIMIT 1), ?1)
)
SELECT start_s, end_s, kind, stop_reason, app, domain, category FROM spans
WHERE start_s >= (
	SELECT COALESCE((SELECT min(start_s) FROM spans
		WHERE start_s >= max(?4, COALESCE(
			(SELECT max(start_s) FROM spans WHERE start_s <= lo - ?3), ?4))
		  AND start_s < lo AND end_s > lo), lo) FROM edge
)
AND start_s < COALESCE((SELECT max(end_s, ?2) FROM spans
	WHERE start_s < ?2 ORDER BY start_s DESC LIMIT 1), ?2)
ORDER BY start_s`

func intersect(ctx context.Context, q queryer, r span.Range, checkedThrough int64) ([]span.Span, error) {
	return readRows(ctx, q, r, checkedThrough, &Attempt{})
}

func readRows(ctx context.Context, q queryer, r span.Range, checkedThrough int64, a *Attempt) ([]span.Span, error) {
	if !r.Valid() {
		return nil, ErrIncompatible
	}
	if checkedThrough > r.Start {
		checkedThrough = math.MinInt64
	}
	rows, err := q.QueryContext(ctx, intersectionSQL, r.Start, r.End, maxSecondsV1, checkedThrough)
	if err != nil {
		return nil, a.failure(ctx, err)
	}
	var out []span.Span
	if err := scan(ctx, rows, record.ErrInvalidHistory, func(v span.Span) { out = append(out, v) }); err != nil {
		if rows.Err() != nil {
			return nil, a.failure(ctx, rows.Err())
		}
		return nil, err
	}
	return out, nil
}

// Overlap invalidates the source file during legacy import, or the local
// history during normal reads. Malformed v1 rows are always format errors.
func scan(ctx context.Context, rows *sql.Rows, overlapErr error, visit func(span.Span)) error {
	defer rows.Close()
	var previous int64
	first := true
	for rows.Next() {
		var r rowV1
		if err := rows.Scan(&r.start, &r.end, &r.kind, &r.reason, &r.id.App, &r.id.Domain, &r.id.Category); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return ErrIncompatible
		}
		v, err := r.decode()
		if err != nil {
			return ErrIncompatible
		}
		if !first && r.start < previous {
			return overlapErr
		}
		previous, first = r.end, false
		if visit != nil {
			visit(v)
		}
	}
	if rows.Err() != nil {
		return storageError(ctx)
	}
	return ctx.Err()
}
