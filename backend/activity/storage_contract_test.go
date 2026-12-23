package activity

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"ohmytai/backend/activity/internal/policy"
	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

// A single-threaded reference editor. Check each matching row against all
// other rows, independently of SQLite's indexed search and record.Plan.
type memoryTimeline struct{ rows []span.Span }

func (m *memoryTimeline) Close() error { return nil }

func (m *memoryTimeline) Update(ctx context.Context, edit func(record.Editor) error) error {
	tx := &memoryTimeline{rows: slices.Clone(m.rows)}
	if err := edit(tx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.rows = tx.rows
	return nil
}

func (m *memoryTimeline) Intersect(ctx context.Context, r span.Range) ([]span.Span, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []span.Span
	for i, v := range m.rows {
		if _, ok := v.Clip(r); !ok {
			continue
		}
		for j, other := range m.rows {
			if _, ok := other.Clip(v.Range()); i != j && ok {
				return nil, record.ErrInvalidHistory
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (m *memoryTimeline) Replace(ctx context.Context, c record.Change) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	n := len(m.rows)
	m.rows = slices.DeleteFunc(m.rows, func(v span.Span) bool { return slices.Contains(c.Remove, v.Range()) })
	if n-len(m.rows) != len(c.Remove) {
		return errors.New("missing row")
	}
	m.rows = append(m.rows, c.Put...)
	slices.SortFunc(m.rows, func(a, b span.Span) int { return cmp.Compare(a.Range().Start, b.Range().Start) })
	return nil
}

type checkedStorage struct {
	storage
	readErr      error
	replacements int
	inject       func(record.Editor, record.Change) error
}

type checkedEditor struct {
	record.Editor
	db *checkedStorage
}

func (db *checkedStorage) Update(ctx context.Context, edit func(record.Editor) error) error {
	return db.storage.Update(ctx, func(e record.Editor) error { return edit(checkedEditor{e, db}) })
}

func (e checkedEditor) Intersect(ctx context.Context, r span.Range) ([]span.Span, error) {
	rows, err := e.Editor.Intersect(ctx, r)
	e.db.readErr = err
	return rows, err
}

func (e checkedEditor) Replace(ctx context.Context, c record.Change) error {
	e.db.replacements++
	if e.db.inject != nil {
		return e.db.inject(e.Editor, c)
	}
	return e.Editor.Replace(ctx, c)
}

func contractStore(t *testing.T, impl string) (*Store, func() any) {
	t.Helper()
	rules := Rules{Apps: map[string]Rule{"Editor": {Category: Work}}}
	if impl == "memory" {
		catalog, err := policy.Compile(internalRules(rules.Apps), nil)
		if err != nil {
			t.Fatal(err)
		}
		m := &memoryTimeline{}
		return &Store{db: m, catalog: catalog}, func() any { return slices.Clone(m.rows) }
	}
	path := filepath.Join(t.TempDir(), "history.db")
	s, err := Open(path, rules)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s, func() any {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
}

func observation(start, end int64, state State) Event {
	return Event{Start: time.Unix(start, 0).UTC(), End: time.Unix(end, 0).UTC(), State: state, App: "Editor"}
}

func TestEditorRejectsOverlapBeforeReplace(t *testing.T) {
	for _, impl := range []string{"sqlite", "memory"} {
		for _, tc := range []struct {
			name   string
			events []Event
		}{
			{"equivalent", []Event{observation(10, 20, Active)}},
			{"locked", []Event{observation(10, 20, Locked)}},
			{"both", []Event{observation(55, 58, Active)}},
			{"left-neighbor", []Event{observation(80, 90, Locked)}},
			{"two-windows", []Event{observation(10, 20, Locked), observation(80, 90, Locked)}},
			{"second-window", []Event{observation(-20, -10, Locked), observation(10, 20, Locked)}},
		} {
			t.Run(impl+"/"+tc.name, func(t *testing.T) {
				ctx := t.Context()
				s, dump := contractStore(t, impl)
				// Seed corrupt history below the planner. No public write can create it.
				var rows []span.Span
				for _, r := range []span.Range{{Start: 0, End: 60}, {Start: 50, End: 100}} {
					v, err := span.Foreground(r, span.Active, span.Identity{App: "Editor", Category: span.Work})
					if err != nil {
						t.Fatal(err)
					}
					rows = append(rows, v)
				}
				if err := s.db.Update(ctx, func(e record.Editor) error { return e.Replace(ctx, record.Change{Put: rows}) }); err != nil {
					t.Fatal(err)
				}
				db := &checkedStorage{storage: s.db}
				s.db = db
				before := dump()
				err := s.Record(ctx, tc.events...)
				changed := !reflect.DeepEqual(before, dump())
				if err != ErrIncompatible || db.readErr != record.ErrInvalidHistory || db.replacements != 0 || changed {
					t.Errorf("public=%v editor=%v replacements=%d changed=%v", err, db.readErr, db.replacements, changed)
				}
				if day, err := s.ReadDay(ctx, time.Unix(0, 0).UTC()); err != ErrIncompatible || !reflect.DeepEqual(day, DaySnapshot{}) {
					t.Error("corrupt day exposed or misclassified")
				}
			})
		}
	}
}

func TestPublicHistoryError(t *testing.T) {
	if publicError(record.ErrInvalidHistory) != ErrIncompatible || publicError(errors.New("private editor detail")) != ErrStorage {
		t.Fatal("history and unrecognized storage errors must stay distinct")
	}
}

func TestPartialReplaceRollbackAndRetry(t *testing.T) {
	// The first and last rows are untouched controls. The middle two rows
	// straddle midnight. One stop replaces them with three final pieces.
	seed := []Event{observation(-200, -180, Active), observation(-120, 0, Active), observation(0, 120, Active), observation(180, 200, Active)}
	cut := observation(-60, 60, Paused)
	for _, impl := range []string{"sqlite", "memory"} {
		t.Run(impl, func(t *testing.T) {
			ctx := t.Context()
			s, _ := contractStore(t, impl)
			ref, _ := contractStore(t, "sqlite")
			for _, store := range []*Store{s, ref} {
				if err := store.Record(ctx, seed...); err != nil {
					t.Fatal(err)
				}
			}
			all := span.Range{Start: -1 << 63, End: 1<<63 - 1}
			capture := func(store *Store) ([]span.Span, [2]DaySnapshot) {
				rows, err := store.db.Intersect(ctx, all)
				if err != nil {
					t.Fatal(err)
				}
				var days [2]DaySnapshot
				for i, second := range []int64{-1, 0} {
					days[i], err = store.ReadDay(ctx, time.Unix(second, 0).UTC())
					if err != nil {
						t.Fatal(err)
					}
				}
				return rows, days
			}
			before, days := capture(s)
			db := &checkedStorage{storage: s.db}
			s.db = db
			// Fail after each proper nonempty prefix: deletes, then inserts.
			for k := 1; k < 5; k++ {
				seen := false
				db.inject = func(e record.Editor, c record.Change) error {
					if len(c.Remove) != 2 || len(c.Put) != 3 {
						t.Fatal("unexpected replacement plan")
					}
					n := min(k, len(c.Remove))
					if err := e.Replace(ctx, record.Change{Remove: c.Remove[:n], Put: c.Put[:k-n]}); err != nil {
						return err
					}
					partial, err := e.Intersect(ctx, all)
					if err != nil {
						return err
					}
					seen = len(partial) == len(before)-n+(k-n) && !slices.Equal(partial, before)
					return errors.New("private injected failure")
				}
				if err := s.Record(ctx, cut); err != ErrStorage || !seen {
					t.Fatalf("prefix %d: error=%v visible=%v", k, err, seen)
				}
				if rows, got := capture(s); !slices.Equal(before, rows) || !reflect.DeepEqual(days, got) {
					t.Fatalf("prefix %d survived rollback", k)
				}
			}
			db.inject = nil
			for _, store := range []*Store{s, ref} {
				if err := store.Record(ctx, cut); err != nil {
					t.Fatal(err)
				}
			}
			rows, got := capture(s)
			want, expected := capture(ref)
			if !slices.Equal(rows, want) || !reflect.DeepEqual(got, expected) || slices.Equal(rows, before) {
				t.Fatal("retry differs from clean write or did not apply")
			}
		})
	}
}
