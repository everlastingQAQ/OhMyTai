package correction

import (
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
)

func out(id, start, end int64) Correction {
	return Correction{ID: id, Start: start, End: end, Made: 1 << 40}
}

func given(id, start, end int64, app string) Correction {
	c := out(id, start, end)
	c.App, c.Category = app, "work"
	return c
}

// at is what the latest correction covering each second says: the meaning the
// overlay has to agree with.
func at(l List, second int64) (int64, bool) {
	var id int64
	for _, c := range l {
		if c.Start <= second && second < c.End {
			id = c.ID
		}
	}
	return id, id != 0
}

func random(r *rand.Rand, n int) List {
	var l List
	for i := range n {
		start := 1 + r.Int64N(200)
		c := out(int64(i+1), start, start+1+r.Int64N(60))
		if r.IntN(2) == 0 {
			c.App, c.Category = []string{"a", "b"}[r.IntN(2)], "work"
		}
		l = append(l, c)
	}
	return l
}

func TestOverlayIsTheLatestAtEverySecond(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		l := random(r, r.IntN(12))
		o := l.Overlay()
		if !slices.IsSortedFunc(o.parts, func(a, b Part) int { return int(a.End - b.Start) }) {
			t.Fatal("parts overlap", o.parts)
		}
		for second := int64(0); second < 270; second++ {
			want, covered := at(l, second)
			got := o.Between(second, second+1)
			if covered != (len(got) == 1) || covered && got[0].ID != want {
				t.Fatalf("second %d of %v: %v, want %d", second, l, got, want)
			}
		}
	}
}

// Split covers the stretch once, in order, and says what is true of each second.
func TestSplitCoversTheStretchOnce(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 3000 {
		l := random(r, r.IntN(10))
		start := 1 + r.Int64N(220)
		end := start + 1 + r.Int64N(80)
		cursor := start
		l.Overlay().Split(start, end, "a", func(from, to int64, part *Part) {
			if from != cursor || to <= from {
				t.Fatal("gap or overlap", from, to, cursor)
			}
			cursor = to
			for second := from; second < to; second++ {
				id, covered := at(l, second)
				changes := covered && l[id-1].App != "a"
				if changes != (part != nil) || part != nil && (part.ID != id || part.App != l[id-1].App) {
					t.Fatal("second", second, l, part)
				}
			}
		})
		if cursor != end {
			t.Fatal("stopped short", cursor, end)
		}
	}
}

func TestAddAndUndo(t *testing.T) {
	var l List
	add := func(c Correction) Correction {
		t.Helper()
		var made Correction
		var err error
		if l, made, err = l.Add(c); err != nil {
			t.Fatal(err)
		}
		return made
	}
	first := add(Correction{Start: 100, End: 200, Made: 500})
	second := add(Correction{Start: 150, End: 250, App: "editor", Category: "work", Made: 400})
	if first.ID != 1 || second.ID != 2 || !l.Valid() {
		t.Fatal(l)
	}
	before := slices.Clone(l)
	rest, gone, err := l.Undo(1)
	if err != nil || gone != first || len(rest) != 1 || rest[0] != second || !slices.Equal(l, before) {
		t.Fatal(rest, gone, err, l)
	}
	if _, _, err := l.Undo(3); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	if got := l.Overlay().parts; len(got) != 2 || got[0].End != 150 || got[1].App != "editor" {
		t.Fatal(got)
	}
	// A stretch reaches to the present and not beyond.
	add(Correction{Start: 400, End: 500, Made: 500})
	for name, c := range map[string]Correction{
		"beyond now":         {Start: 400, End: 501, Made: 500},
		"empty":              {Start: 400, End: 400, Made: 500},
		"backwards":          {Start: 400, End: 399, Made: 500},
		"too long":           {Start: 1, End: MaxSeconds + 2, Made: 1 << 40},
		"before time":        {Start: 0, End: 10, Made: 500},
		"a category alone":   {Start: 1, End: 10, Category: "work", Made: 500},
		"an app without one": {Start: 1, End: 10, App: "editor", Made: 500},
		"not a category":     {Start: 1, End: 10, App: "editor", Category: "Work", Made: 500},
		"not an app's name":  {Start: 1, End: 10, App: `C:\x.exe`, Category: "work", Made: 500},
	} {
		if _, _, err := l.Add(c); !errors.Is(err, ErrInvalid) {
			t.Error(name, err)
		}
	}
	full := make(List, MaxCount)
	for i := range full {
		full[i] = out(int64(i+1), 1, 2)
	}
	if kept, _, err := full.Add(Correction{Start: 1, End: 2, Made: 2}); !errors.Is(err, ErrFull) || len(kept) != MaxCount || !full.Valid() {
		t.Fatal(err)
	}
	for name, bad := range map[string]List{"order": {out(2, 1, 2), out(1, 1, 2)}, "twice": {out(1, 1, 2), out(1, 1, 2)}, "no id": {out(0, 1, 2)}} {
		if bad.Valid() {
			t.Error(name)
		}
	}
}
