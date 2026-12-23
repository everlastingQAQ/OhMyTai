package record

import (
	"cmp"
	"container/heap"
	"errors"
	"slices"

	"ohmytai/backend/activity/internal/span"
)

// ErrInvalidHistory identifies malformed or overlapping rows from the editor.
var ErrInvalidHistory = errors.New("invalid stored observations")

// Plan resolves complete, ordered old rows together with an arbitrary batch.
// Keep equivalent old winners intact. Every new piece is clipped from one
// source so adjacent observations cannot create an oversized stored row.
func Plan(old, candidates []span.Span) (Change, error) {
	if len(old) == 0 && len(candidates) == 1 && candidates[0].Range().Valid() {
		return Change{Put: slices.Clone(candidates)}, nil
	}
	pending := make([]source, 0, len(old)+len(candidates))
	for i := range old {
		if !old[i].Range().Valid() || i > 0 && old[i-1].Range().End > old[i].Range().Start {
			return Change{}, ErrInvalidHistory
		}
		pending = append(pending, source{v: &old[i], original: i})
	}
	for i := range candidates {
		if !candidates[i].Range().Valid() {
			return Change{}, span.ErrInvalid
		}
		pending = append(pending, source{v: &candidates[i], original: -1})
	}
	slices.SortFunc(pending, func(a, b source) int { return cmp.Compare(a.v.Range().Start, b.v.Range().Start) })
	var change Change
	keep := make([]bool, len(old))
	sweep(pending, func(winner *source, r span.Range) {
		if winner.original >= 0 && r == winner.v.Range() {
			keep[winner.original] = true
			return
		}
		piece, _ := winner.v.Clip(r)
		change.Put = append(change.Put, piece)
	})
	for i, v := range old {
		if !keep[i] {
			change.Remove = append(change.Remove, v.Range())
		}
	}
	return change, nil
}

type source struct {
	v        *span.Span
	original int // old row index, or -1 for a candidate
}

// Only a new start or the end of the current winner can affect the result.
// Discard expired lower-priority entries lazily when they reach the root.
func sweep(pending []source, emit func(*source, span.Range)) {
	if len(pending) == 0 {
		return
	}
	var live contenders
	var winner *source
	now := pending[0].v.Range().Start
	start := now
	for {
		for len(live) > 0 && live[0].v.Range().End <= now {
			heap.Pop(&live)
		}
		for len(pending) > 0 && pending[0].v.Range().Start == now {
			heap.Push(&live, &pending[0])
			pending = pending[1:]
		}
		var next *source
		if len(live) > 0 {
			next = live[0]
		}
		if next != winner {
			if winner != nil {
				emit(winner, span.Range{Start: start, End: now})
			}
			winner, start = next, now
		}
		if winner == nil {
			if len(pending) == 0 {
				return
			}
			now = pending[0].v.Range().Start
		} else {
			now = winner.v.Range().End
			if len(pending) > 0 {
				now = min(now, pending[0].v.Range().Start)
			}
		}
	}
}

type contenders []*source

func (h contenders) Len() int { return len(h) }

func (h contenders) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

func (h contenders) Less(i, j int) bool {
	a, b := h[i], h[j]
	if c := compare(*a.v, *b.v); c != 0 {
		return c < 0
	}
	if a.original != b.original {
		return a.original > b.original
	}
	// Equal candidates use the earliest start then the longest coverage.
	x, y := a.v.Range(), b.v.Range()
	if x.Start != y.Start {
		return x.Start < y.Start
	}
	return x.End > y.End
}

func (h *contenders) Push(x any) { *h = append(*h, x.(*source)) }

func (h *contenders) Pop() any {
	i := len(*h) - 1
	v := (*h)[i]
	*h = (*h)[:i]
	return v
}
