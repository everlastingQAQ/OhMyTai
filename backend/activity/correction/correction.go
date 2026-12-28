// Package correction holds the rules of correcting recorded time by hand: a
// stretch is taken out, or given to another app. What was recorded is never
// changed. Corrections lie over it and are applied when it is read, so undoing
// one gives back exactly what was there.
//
// It knows no files, settings or pages: times, and apps by their stored names.
package correction

import (
	"cmp"
	"container/heap"
	"errors"
	"slices"

	"ohmytai/backend/activity/internal/span"
)

// Correction is one thing the user did to the stretch [Start, End), in Unix
// seconds. With an App the counted time in it is that app's; without one it is
// taken out. Time that does not count (idle, pauses, lock, sleep, gaps) stays
// what it is, so nothing is ever added.
type Correction struct {
	// ID grows with every correction: the later one wins where two overlap.
	ID    int64 `json:"id"`
	Start int64 `json:"start"`
	End   int64 `json:"end"`
	// App is the stored name the time is given to, and Category what that app's
	// records are kept under; both empty: the time is taken out.
	App      string `json:"app,omitempty"`
	Category string `json:"category,omitempty"`
	// Made is when it was made, in Unix seconds. It orders nothing: a clock
	// may have been set back. The stretches of one change share it, and no
	// other change has it, so it may run a second or so ahead.
	Made int64 `json:"made"`
}

// Bounds. A stretch is a part of one day of the timeline; twice the longest
// day leaves room across midnight and a clock change.
const (
	MaxSeconds = 48 * 3600
	MaxCount   = 10000
)

var (
	ErrInvalid = errors.New("correction: invalid")
	ErrFull    = errors.New("correction: too many corrections")
	ErrUnknown = errors.New("correction: no such correction")
)

// Valid reports whether c is well formed.
func (c Correction) Valid() bool {
	if c.ID < 1 || c.Start < 1 || c.End <= c.Start || c.End-c.Start > MaxSeconds || c.Made < 0 {
		return false
	}
	if c.App == "" {
		return c.Category == ""
	}
	return span.ValidName(c.App) && span.Category(c.Category).Valid()
}

// List is the corrections in force, the earliest first.
type List []Correction

// Valid reports whether every correction is, in the order they were made.
func (l List) Valid() bool {
	if len(l) > MaxCount {
		return false
	}
	for i, c := range l {
		if !c.Valid() || i > 0 && c.ID <= l[i-1].ID {
			return false
		}
	}
	return true
}

// Add returns the list with c at its end, under an ID of its own. A stretch
// may reach to the moment it is made and not beyond: what is recorded later is
// not corrected in advance. l is not changed.
func (l List) Add(c Correction) (List, Correction, error) {
	c.ID = 1
	if n := len(l); n > 0 {
		c.ID = l[n-1].ID + 1
	}
	if !c.Valid() || c.End > c.Made {
		return l, Correction{}, ErrInvalid
	}
	if len(l) >= MaxCount {
		return l, Correction{}, ErrFull
	}
	return append(slices.Clip(l), c), c, nil
}

// Undo returns the list without the correction id, and that correction. What
// it lay over shows again. l is not changed.
func (l List) Undo(id int64) (List, Correction, error) {
	i, ok := slices.BinarySearchFunc(l, id, func(c Correction, id int64) int { return cmp.Compare(c.ID, id) })
	if !ok {
		return l, Correction{}, ErrUnknown
	}
	return slices.Delete(slices.Clone(l), i, i+1), l[i], nil
}

// Part is a stretch on which one correction is in force.
type Part struct {
	Start, End, ID int64
	App, Category  string // empty: taken out
	// Was is filled in for a day: of a part taken out, the recorded app that
	// most of it was. Lists and overlays do not have it.
	Was string
}

// Overlay is a list as it applies: parts that do not overlap, in order of
// time. The zero value corrects nothing. It is never changed once made.
type Overlay struct {
	parts []Part
	same  func(a, b string) bool // nil: only the very same name is the same app
}

// Overlay resolves the list: at every second the latest correction that covers
// it is the one in force.
func (l List) Overlay() Overlay {
	if len(l) == 0 {
		return Overlay{}
	}
	starting := slices.Clone(l)
	slices.SortFunc(starting, func(a, b Correction) int { return cmp.Compare(a.Start, b.Start) })
	edges := make([]int64, 0, 2*len(l))
	for _, c := range l {
		edges = append(edges, c.Start, c.End)
	}
	slices.Sort(edges)
	edges = slices.Compact(edges)
	var open latest
	var o Overlay
	next := 0
	for i := 0; i+1 < len(edges); i++ {
		at := edges[i]
		for next < len(starting) && starting[next].Start <= at {
			heap.Push(&open, starting[next])
			next++
		}
		for len(open) > 0 && open[0].End <= at {
			heap.Pop(&open)
		}
		if len(open) == 0 {
			continue
		}
		c := open[0]
		if n := len(o.parts); n > 0 && o.parts[n-1].ID == c.ID && o.parts[n-1].End == at {
			o.parts[n-1].End = edges[i+1]
			continue
		}
		o.parts = append(o.parts, Part{Start: at, End: edges[i+1], ID: c.ID, App: c.App, Category: c.Category})
	}
	return o
}

// latest is a heap of the corrections open at a moment, the latest on top.
type latest []Correction

func (h latest) Len() int           { return len(h) }
func (h latest) Less(i, j int) bool { return h[i].ID > h[j].ID }
func (h latest) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *latest) Push(v any)        { *h = append(*h, v.(Correction)) }
func (h *latest) Pop() any {
	old := *h
	n := len(old)
	v := old[n-1]
	*h = old[:n-1]
	return v
}

// Treating is o for a reader to whom several names are one app: same says
// whether two are. Time recorded under any name of an app is already that
// app's. What the names are, and why, is the caller's to know.
func (o Overlay) Treating(same func(a, b string) bool) Overlay {
	o.same = same
	return o
}

// Empty: nothing is corrected.
func (o Overlay) Empty() bool { return len(o.parts) == 0 }

// from is the place of the first part that ends after at.
func (o Overlay) from(at int64) int {
	i, _ := slices.BinarySearchFunc(o.parts, at, func(p Part, at int64) int {
		if p.End <= at {
			return -1
		}
		return 1
	})
	return i
}

// Between are the parts within [start, end), cut to it.
func (o Overlay) Between(start, end int64) []Part {
	var out []Part
	for i := o.from(start); i < len(o.parts) && o.parts[i].Start < end; i++ {
		p := o.parts[i]
		p.Start, p.End = max(p.Start, start), min(p.End, end)
		out = append(out, p)
	}
	return out
}

// Split cuts the counted time [start, end) of app into pieces that cover it in
// order. A piece with a nil part stays as recorded; one with a part is taken
// out, or given to the part's app. Time already of that app is not given to it
// (Treating says which names are that app).
func (o Overlay) Split(start, end int64, app string, piece func(start, end int64, part *Part)) {
	at := start
	for i := o.from(start); i < len(o.parts) && o.parts[i].Start < end; i++ {
		p := o.parts[i]
		if p.App == app || p.App != "" && o.same != nil && o.same(p.App, app) {
			continue
		}
		from, to := max(p.Start, start), min(p.End, end)
		if at < from {
			piece(at, from, nil)
		}
		piece(from, to, &p)
		at = to
	}
	if at < end {
		piece(at, end, nil)
	}
}
