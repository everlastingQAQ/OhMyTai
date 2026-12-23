package sqlitestore

import (
	"slices"
	"testing"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

func openDB(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func must(v span.Span, err error) span.Span {
	if err != nil {
		panic(err)
	}
	return v
}

func active(start, end int64) span.Span {
	return must(span.Foreground(span.Range{Start: start, End: end}, span.Active, span.Identity{App: "Editor", Category: span.Work}))
}

func stopped(start, end int64, c span.StopCause) span.Span {
	return must(span.Stopped(span.Range{Start: start, End: end}, c))
}

func write(t *testing.T, db *DB, vs ...span.Span) {
	t.Helper()
	if err := record.Write(t.Context(), db, vs); err != nil {
		t.Fatal(err)
	}
}

func assertRows(t *testing.T, db *DB, want ...span.Span) {
	t.Helper()
	got, err := db.Intersect(t.Context(), span.Range{Start: -86400, End: 86400})
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("rows %+v, %v, want %+v", got, err, want)
	}
}
