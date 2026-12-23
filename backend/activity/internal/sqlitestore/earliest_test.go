package sqlitestore

import (
	"testing"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

func TestEarliestForeground(t *testing.T) {
	ctx := t.Context()
	d, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	// Empty table returns (0, false, nil).
	if sec, ok, err := d.EarliestForeground(ctx); err != nil || ok || sec != 0 {
		t.Fatalf("empty: got (%d, %v, %v), want (0, false, nil)", sec, ok, err)
	}

	// Only Stop (kind=4) and Silent (kind=0) rows return (0, false, nil).
	stopRow, err := span.Stopped(span.Range{Start: 1000, End: 1060}, span.Paused)
	if err != nil {
		t.Fatal(err)
	}
	silentRow, err := span.Background(span.Range{Start: 1100, End: 1160})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Update(ctx, func(e record.Editor) error {
		return e.Replace(ctx, record.Change{Put: []span.Span{stopRow, silentRow}})
	}); err != nil {
		t.Fatal(err)
	}
	if sec, ok, err := d.EarliestForeground(ctx); err != nil || ok || sec != 0 {
		t.Fatalf("stop+silent only: got (%d, %v, %v), want (0, false, nil)", sec, ok, err)
	}

	// Insert Active, then earlier Video, then even earlier Idle; each foreground
	// kind (1, 2, 3) pulls EarliestForeground earlier while ignoring Stop/Silent.
	id := span.Identity{App: "Editor", Category: span.Work}
	cases := []struct {
		kind  span.Kind
		start int64
	}{
		{span.Active, 5000},
		{span.Video, 4000},
		{span.Idle, 3000},
	}
	for _, tc := range cases {
		row, err := span.Foreground(span.Range{Start: tc.start, End: tc.start + 60}, tc.kind, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Update(ctx, func(e record.Editor) error {
			return e.Replace(ctx, record.Change{Put: []span.Span{row}})
		}); err != nil {
			t.Fatal(err)
		}
		sec, ok, err := d.EarliestForeground(ctx)
		if err != nil || !ok || sec != tc.start {
			t.Fatalf("after kind=%d start=%d: got (%d, %v, %v)", tc.kind, tc.start, sec, ok, err)
		}
	}

	// A malformed earliest foreground row is rejected as ErrIncompatible.
	if _, err := d.db.ExecContext(ctx, `INSERT INTO spans(start_s, end_s, kind, stop_reason, app, domain, category)
		VALUES(2000, 2060, 3, 0, 'Editor', '', 'invalid_category')`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.EarliestForeground(ctx); err != ErrIncompatible {
		t.Fatalf("corrupt earliest row: got %v, want ErrIncompatible", err)
	}
}
