package record

import (
	"cmp"
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"ohmytai/backend/activity/internal/span"
)

type memory struct {
	rows   []span.Span
	calls  string
	reads  []span.Range
	failAt int
}

var fault = errors.New("editor fault")

func (f *memory) Update(ctx context.Context, fn func(Editor) error) error {
	f.calls += "U"
	return fn(f)
}

func (f *memory) Intersect(ctx context.Context, r span.Range) ([]span.Span, error) {
	f.calls += "I"
	if len(f.calls) == f.failAt {
		return nil, fault
	}
	f.reads = append(f.reads, r)
	var rows []span.Span
	for _, v := range f.rows {
		if _, ok := v.Clip(r); ok {
			rows = append(rows, v)
		}
	}
	return rows, nil
}

func (f *memory) Replace(ctx context.Context, c Change) error {
	f.calls += "R"
	if len(f.calls) == f.failAt {
		return fault
	}
	old := len(f.rows)
	f.rows = slices.DeleteFunc(f.rows, func(v span.Span) bool { return slices.Contains(c.Remove, v.Range()) })
	if old-len(f.rows) != len(c.Remove) {
		return errors.New("wrong removals")
	}
	f.rows = append(f.rows, c.Put...)
	slices.SortFunc(f.rows, func(x, y span.Span) int { return cmp.Compare(x.Range().Start, y.Range().Start) })
	return nil
}

func TestWriteSparseBatch(t *testing.T) {
	shared := must(span.Background(span.Range{Start: 0, End: 600}))
	const distant = 90 * 86400
	batch := []span.Span{
		must(span.Background(span.Range{Start: distant, End: distant + 1})),
		must(span.Stopped(span.Range{Start: 240, End: 300}, span.Locked)),
		must(span.Stopped(span.Range{Start: 60, End: 100}, span.Paused)),
		must(span.Stopped(span.Range{Start: 100, End: 120}, span.Paused)),
	}
	for _, tc := range []struct {
		fail int
		want string
		err  error
	}{{0, "UIIR", nil}, {2, "UI", fault}, {3, "UII", fault}, {4, "UIIR", fault}} {
		db := &memory{rows: []span.Span{shared}, failAt: tc.fail}
		if err := Write(t.Context(), db, batch); err != tc.err || db.calls != tc.want {
			t.Fatalf("calls %v, error %v", db.calls, err)
		}
		if tc.fail == 0 {
			if !slices.Equal(db.reads, []span.Range{{Start: 60, End: 120}, batch[0].Range()}) {
				t.Fatal(db.reads)
			}
			if len(db.rows) != 7 || db.rows[3].Range() != (span.Range{Start: 120, End: 240}) {
				t.Fatal(db.rows)
			}
		}
	}
	db := &memory{}
	if err := Write(t.Context(), db, nil); err != nil || db.calls != "U" {
		t.Fatal("empty batch skipped version check or edited data")
	}
}

func TestPerSecondDifferential(t *testing.T) {
	// Fixture order is the reference ranking, independent of compare and sweep.
	random := rand.New(rand.NewPCG(318, 69))
	const seconds = 160
	choices := priorityFixtures(span.Range{Start: 0, End: seconds})
	for trial := range 300 {
		var want [seconds]span.Span
		var rank [seconds]int
		var batch []span.Span
		for range 1 + random.IntN(80) {
			start := random.IntN(seconds)
			end := min(seconds, start+1+random.IntN(30))
			index := random.IntN(len(choices))
			v, _ := choices[index].Clip(span.Range{Start: int64(start), End: int64(end)})
			batch = append(batch, v)
			for s := start; s < end; s++ {
				if rank[s] == 0 || index+1 < rank[s] {
					rank[s] = index + 1
					want[s], _ = v.Clip(span.Range{Start: int64(s), End: int64(s + 1)})
				}
			}
		}
		for _, step := range []int{len(batch), 1 + random.IntN(9), 1} {
			random.Shuffle(len(batch), func(i, j int) { batch[i], batch[j] = batch[j], batch[i] })
			db := &memory{}
			for part := range slices.Chunk(batch, step) {
				if err := Write(t.Context(), db, part); err != nil {
					t.Fatal(err)
				}
			}
			var got [seconds]span.Span
			for _, v := range db.rows {
				for s := v.Range().Start; s < v.Range().End; s++ {
					if got[s] != (span.Span{}) {
						t.Fatalf("trial %d: overlapping results", trial)
					}
					got[s], _ = v.Clip(span.Range{Start: s, End: s + 1})
				}
			}
			if got != want {
				t.Fatalf("trial %d, batch size %d: per-second winners differ", trial, step)
			}
			db.calls = ""
			if err := Write(t.Context(), db, batch); err != nil || strings.Contains(db.calls, "R") {
				t.Fatalf("trial %d: replay wrote rows", trial)
			}
		}
	}
}

func TestWritePartlyCoveredWindow(t *testing.T) {
	old := must(span.Background(span.Range{Start: 0, End: 50}))
	a := must(span.Stopped(span.Range{Start: 0, End: 10}, span.Paused))
	b := must(span.Stopped(span.Range{Start: 40, End: 60}, span.Locked))
	db := &memory{rows: []span.Span{old}}
	if err := Write(t.Context(), db, []span.Span{b, a}); err != nil {
		t.Fatal(err)
	}
	gap := must(span.Background(span.Range{Start: 10, End: 40}))
	if !slices.Equal(db.reads, []span.Range{a.Range(), b.Range()}) || !slices.Equal(db.rows, []span.Span{a, gap, b}) {
		t.Fatal(db.reads, db.rows)
	}
}
