package sqlitestore

import (
	"bytes"
	"context"
	"database/sql"
	"math"
	"slices"
	"testing"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

func TestIntersectContract(t *testing.T) {
	db := openDB(t, ":memory:")
	a, b := active(5, 20), stopped(30, 40, span.Locked)
	write(t, db, a, b)
	type reader interface {
		Intersect(context.Context, span.Range) ([]span.Span, error)
	}
	check := func(r reader) {
		t.Helper()
		for _, tc := range []struct {
			start, end int64
			want       []span.Span
		}{
			{0, 5, nil}, {20, 30, nil}, {40, 100, nil}, {6, 8, []span.Span{a}}, {19, 31, []span.Span{a, b}}, {20, 40, []span.Span{b}},
		} {
			got, err := r.Intersect(t.Context(), span.Range{Start: tc.start, End: tc.end})
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("range %+v: %v, %v", tc, got, err)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, err := r.Intersect(ctx, a.Range()); err != context.Canceled || got != nil {
			t.Fatalf("canceled: %v %v", got, err)
		}
	}
	check(db)
	calls := 0
	err := db.Update(t.Context(), func(e record.Editor) error {
		calls++
		check(e)
		if err := e.Replace(t.Context(), record.Change{Remove: []span.Range{a.Range()}}); err != nil {
			return err
		}
		if got, err := e.Intersect(t.Context(), a.Range()); err != nil || len(got) != 0 {
			t.Fatal("editor did not read its own changes")
		}
		return context.Canceled
	})
	if calls != 1 || err != context.Canceled {
		t.Fatal("transaction callback contract")
	}
	assertRows(t, db, a, b)
}

func TestRejectMalformedReadAndEdit(t *testing.T) {
	for _, bad := range []struct {
		rows string
		want error
	}{
		{"(10,40,3,'A','','work',0),(20,35,4,'','','',1)", record.ErrInvalidHistory},
		{"(10,40,3,'','','work',0)", ErrIncompatible},
		{"(10,40,3,'A','HOST.example.','work',0)", ErrIncompatible},
		{"(10,40,3,'A','','invalid',0)", ErrIncompatible},
		{"(10,86411,4,'','','',1)", ErrIncompatible},
		{"(-100000,50,4,'','','',1)", ErrIncompatible},
	} {
		path := syntheticDB(t, testV1DDL, "PRAGMA application_id=0x4f4d5441", "PRAGMA user_version=1",
			"INSERT INTO spans VALUES (0,5,4,'','','',0),"+bad.rows)
		before := contents(t, path)
		db := openDB(t, path)
		for _, start := range []int64{0, 25} {
			r := span.Range{Start: start, End: 30}
			if got, err := db.Intersect(t.Context(), r); err != bad.want || got != nil {
				t.Fatalf("partial or invalid rows: %v, %v", got, err)
			}
			if err := record.Write(t.Context(), db, []span.Span{stopped(start, 30, span.Paused)}); err != bad.want {
				t.Fatalf("edit: %v", err)
			}
		}
		if err := db.Close(); err != nil || !bytes.Equal(before, contents(t, path)) {
			t.Fatal("invalid database modified")
		}
	}
}

type interrupted struct{ db *sql.DB }

func (q interrupted) QueryContext(ctx context.Context, _ string, _ ...any) (*sql.Rows, error) {
	// The second row raises an integer-overflow error during iteration.
	return q.db.QueryContext(ctx, `SELECT 1,2,4,0,'','','' UNION ALL SELECT 2,abs(-9223372036854775808),4,0,'','',''`)
}

func TestReadFailureDropsEarlierRows(t *testing.T) {
	db := openDB(t, ":memory:")
	rows, err := intersect(t.Context(), interrupted{db.db}, span.Range{Start: 0, End: 5}, math.MinInt64)
	if rows != nil || err != ErrStorage {
		t.Fatalf("partial read: %v, %v", rows, err)
	}
	assertRows(t, db)
}

func TestCanceledBeforeCommitAndBeforeBegin(t *testing.T) {
	db := openDB(t, ":memory:")
	original := active(0, 10)
	write(t, db, original)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := db.Update(ctx, func(e record.Editor) error {
		if err := e.Replace(ctx, record.Change{Remove: []span.Range{original.Range()}}); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if err != context.Canceled {
		t.Fatalf("canceled transaction: %v", err)
	}
	assertRows(t, db, original)
	fail := func(record.Editor) error { t.Fatal("unexpected callback"); return nil }
	if err := db.Update(ctx, fail); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := db.db.Exec("PRAGMA user_version=2"); err != nil {
		t.Fatal(err)
	}
	if err := db.Update(t.Context(), fail); err != ErrIncompatible {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Update(t.Context(), fail); err != ErrStorage {
		t.Fatal(err)
	}
}

func TestDeferredCommitFailureRollsBack(t *testing.T) {
	db := openDB(t, ":memory:")
	original := active(0, 10)
	write(t, db, original)
	// TEMP objects keep the main schema intact. The insert succeeds, only
	// COMMIT can discover the missing parent of this deferred foreign key.
	_, err := db.db.Exec(`PRAGMA foreign_keys=ON;
 CREATE TEMP TABLE parent(id INTEGER PRIMARY KEY);
 CREATE TEMP TABLE child(id INTEGER REFERENCES parent(id) DEFERRABLE INITIALLY DEFERRED);
 CREATE TEMP TRIGGER fault AFTER INSERT ON spans BEGIN INSERT INTO child VALUES(1); END`)
	if err != nil {
		t.Fatal(err)
	}
	edited := false
	err = db.Update(t.Context(), func(e record.Editor) error {
		if err := e.Replace(t.Context(), record.Change{Remove: []span.Range{original.Range()}, Put: []span.Span{stopped(0, 10, span.Locked)}}); err != nil {
			return err
		}
		edited = true
		return nil
	})
	if !edited || err != ErrStorage {
		t.Fatalf("expected failure at commit: %v, %v", edited, err)
	}
	assertRows(t, db, original)
	if _, err := db.db.Exec("DROP TRIGGER fault"); err != nil {
		t.Fatal(err)
	}
	write(t, db, stopped(0, 10, span.Paused))
	assertRows(t, db, stopped(0, 10, span.Paused))
}

func TestSparseOverlappingRows(t *testing.T) {
	path := syntheticDB(t, testV1DDL, "PRAGMA application_id=0x4f4d5441", "PRAGMA user_version=1",
		"INSERT INTO spans VALUES (0,60,3,'A','','work',0),(50,100,3,'B','','work',0)")
	before := contents(t, path)
	db := openDB(t, path)
	for _, batch := range [][]span.Span{
		{stopped(0, 100, span.Paused)},
		{stopped(0, 10, span.Paused), stopped(90, 100, span.Paused)},
	} {
		if err := record.Write(t.Context(), db, batch); err != record.ErrInvalidHistory {
			t.Fatalf("%d windows: %v", len(batch), err)
		}
	}
	if err := db.Close(); err != nil || !bytes.Equal(before, contents(t, path)) {
		t.Fatal("corrupt history was modified")
	}
}

func TestIntersectRechecksAfterEditsAndBackwardsReads(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name   string
		first  span.Range
		insert bool
	}{
		{"adjacent to verified edge", span.Range{Start: -501, End: -500}, false},
		{"backwards", span.Range{Start: 100, End: 200}, false},
		{"after edit", span.Range{Start: -5, End: 0}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openDB(t, ":memory:")
			pause := stopped(-500, 100, span.Paused)
			// Deliberately corrupt the transaction with a hidden pause.
			write(t, db, active(-490, -450), active(-410, -390))
			err := db.Update(ctx, func(e record.Editor) error {
				insert := func() {
					t.Helper()
					if err := e.Replace(ctx, record.Change{Put: []span.Span{pause}}); err != nil {
						t.Fatal(err)
					}
				}
				if !tc.insert {
					insert()
				}
				if rows, err := e.Intersect(ctx, tc.first); err != nil || len(rows) != 0 {
					t.Fatalf("first read: %v, %v", rows, err)
				}
				if tc.insert {
					insert()
				}
				_, err := e.Intersect(ctx, span.Range{Start: 0, End: 60})
				return err
			})
			if err != record.ErrInvalidHistory {
				t.Fatalf("second read: %v", err)
			}
			assertRows(t, db, active(-490, -450), active(-410, -390))
		})
	}
}

func TestUpdatePreservesCallbackErrors(t *testing.T) {
	db := openDB(t, ":memory:")
	// Exercise the planner fallback independently of the query's own
	// overlap guard. An invalid new candidate is a different failure.
	_, history := record.Plan([]span.Span{active(0, 60), active(50, 100)}, nil)
	_, input := record.Plan(nil, []span.Span{{}})
	for _, tc := range []struct{ cause, want error }{
		{history, record.ErrInvalidHistory},
		{input, span.ErrInvalid},
		{context.Canceled, context.Canceled},
		{ErrStorage, ErrStorage},
	} {
		if err := db.Update(t.Context(), func(record.Editor) error { return tc.cause }); err != tc.want {
			t.Fatalf("callback returned %v, got %v, want %v", tc.cause, err, tc.want)
		}
	}
}
