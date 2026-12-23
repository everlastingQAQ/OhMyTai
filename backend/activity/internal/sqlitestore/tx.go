package sqlitestore

import (
	"context"
	"database/sql"
	"math"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

type editor struct {
	tx     *sql.Tx
	result *Attempt
	// An ordered series of reads in this transaction need only check new
	// starts beyond the last verified edge. Invalidate on any edit.
	checkedThrough int64
}

func (d *DB) Update(ctx context.Context, edit func(record.Editor) error) error {
	_, err := d.Try(ctx, edit, false)
	return err
}

// Try owns the transaction through synchronous rollback or the return of
// Commit. Do not let database/sql's cancellation watcher race either. Legacy
// callers can still veto a write before the commit by canceling ctx.
func (d *DB) Try(ctx context.Context, edit func(record.Editor) error, readOnly bool) (a Attempt, err error) {
	a.Stage = Begin
	if err = ctx.Err(); err != nil {
		a.Trusted = d.Trusted()
		return
	}
	tx, err := d.db.BeginTx(context.Background(), nil)
	if err != nil {
		err = a.failure(ctx, err)
		return a, err
	}
	defer tx.Rollback() // panic guard, a no-op once settled
	a.Stage = Statement
	format, err := identify(context.Background(), tx)
	switch {
	case err != nil:
		err = a.failure(ctx, err)
	case format != current:
		err = ErrIncompatible
	default:
		err = edit(&editor{tx: tx, result: &a, checkedThrough: math.MinInt64})
		if err == nil {
			err = ctx.Err()
		}
	}
	if err != nil || readOnly {
		a.Outcome = CleanRollback
		if rb := tx.Rollback(); rb != nil {
			a.Outcome = RollbackFailed
			if err == nil {
				err = ErrUntrusted
			}
		} else {
			a.Trusted = d.Trusted()
		}
		return a, err
	}
	a.Stage = Commit
	if err = tx.Commit(); err != nil {
		err = a.commitError(err)
		return a, err
	}
	a.Outcome = Committed
	a.Trusted = d.Trusted()
	return a, nil
}

func (e *editor) Intersect(ctx context.Context, r span.Range) ([]span.Span, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := readRows(context.Background(), e.tx, r, e.checkedThrough, e.result)
	if err == nil {
		e.checkedThrough = r.End
	}
	return rows, err
}

func (e *editor) Replace(ctx context.Context, c record.Change) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Keep the driver's statement lifetime independent of a legacy
	// caller's cancellation. Try checks for a veto before Commit.
	ctx = context.Background()
	e.checkedThrough = math.MinInt64
	for _, r := range c.Remove {
		res, err := e.tx.ExecContext(ctx, "DELETE FROM spans WHERE start_s=? AND end_s=?", r.Start, r.End)
		if err != nil {
			return e.result.failure(ctx, err)
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return e.result.failure(ctx, err)
		}
	}
	for _, v := range c.Put {
		x, err := encodeV1(v)
		if err != nil {
			return err
		}
		res, err := e.tx.ExecContext(ctx, `INSERT INTO spans (start_s, end_s, kind, stop_reason, app, domain, category)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, x.start, x.end, x.kind, x.reason, x.id.App, x.id.Domain, x.id.Category)
		if err != nil {
			return e.result.failure(ctx, err)
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return e.result.failure(ctx, err)
		}
	}
	return nil
}
