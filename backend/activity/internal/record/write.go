package record

import (
	"cmp"
	"context"
	"slices"

	"ohmytai/backend/activity/internal/span"
)

// Atomic checks compatibility and calls edit once in the same transaction.
// Return the callback's error unchanged. An error at commit may have
// crossed the commit point. Only the storage layer can classify it.
type Atomic interface {
	Update(ctx context.Context, edit func(Editor) error) error
}

// Editor is valid only during Update. Intersect returns complete, disjoint
// rows in start order, including changes already made in the transaction.
// Check every matching row over its full extent, including both tails
// outside the request and conflicts with rows not returned by this query.
// On overlap return no rows and ErrInvalidHistory, even for a replay.
// Plan can only check the rows it receives, possibly across several windows.
type Editor interface {
	Intersect(context.Context, span.Range) ([]span.Span, error)
	Replace(context.Context, Change) error
}

type Change struct {
	Remove []span.Range
	Put    []span.Span
}

// Write reads the sparse union of requested ranges in one transaction.
// Even an empty batch must pass the transaction's version check.
func Write(ctx context.Context, db Atomic, batch []span.Span) error {
	return db.Update(ctx, func(e Editor) error { return Apply(ctx, e, batch) })
}

func (c Change) Empty() bool { return len(c.Remove) == 0 && len(c.Put) == 0 }

func Apply(ctx context.Context, e Editor, batch []span.Span) error {
	c, err := Pending(ctx, e, batch)
	if err != nil || c.Empty() {
		return err
	}
	return e.Replace(ctx, c)
}

// Pending is the same read-only decision for an initial write and for
// verifying an ambiguous commit. Never infer success from aggregate totals.
func Pending(ctx context.Context, e Editor, batch []span.Span) (Change, error) {
	windows := windowsFor(batch)
	var old []span.Span
	for _, r := range windows {
		// A complete old row can cover several disjoint request windows.
		// The editor has already verified its entire extent.
		if len(old) > 0 && old[len(old)-1].Range().End >= r.End {
			continue
		}
		rows, err := e.Intersect(ctx, r)
		if err != nil {
			return Change{}, err
		}
		// Only the last complete row can extend across a gap to the
		// next window. Keep that source once, with both tails intact.
		if len(old) > 0 && len(rows) > 0 && old[len(old)-1] == rows[0] {
			rows = rows[1:]
		}
		old = append(old, rows...)
	}
	if err := ctx.Err(); err != nil {
		return Change{}, err
	}
	return Plan(old, batch)
}

func windowsFor(batch []span.Span) []span.Range {
	ranges := make([]span.Range, len(batch))
	for i, v := range batch {
		ranges[i] = v.Range()
	}
	slices.SortFunc(ranges, func(a, b span.Range) int { return cmp.Compare(a.Start, b.Start) })
	merged := ranges[:0]
	for _, r := range ranges {
		if n := len(merged); n > 0 && merged[n-1].End >= r.Start {
			merged[n-1].End = max(merged[n-1].End, r.End)
		} else {
			merged = append(merged, r)
		}
	}
	return merged
}
