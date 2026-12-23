package sqlitestore

import (
	"bytes"
	"path/filepath"
	"testing"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

// Exact sqlite_schema.sql produced by 4185ed2, independent of the writer.
const testV1DDL = `CREATE TABLE spans (
	start_s INTEGER PRIMARY KEY,
	end_s INTEGER NOT NULL CHECK (end_s > start_s),
	kind INTEGER NOT NULL CHECK (kind BETWEEN 0 AND 4),
	app TEXT NOT NULL,
	domain TEXT NOT NULL,
	category TEXT NOT NULL, stop_reason INTEGER NOT NULL DEFAULT 0 CHECK (stop_reason BETWEEN 0 AND 5 AND (kind = 4 OR stop_reason = 0)),
	CHECK (kind IN (1, 2, 3) OR (app = '' AND domain = '' AND category = ''))
) STRICT`

func TestVersionOneCompatibility(t *testing.T) {
	path := syntheticDB(t, testV1DDL, "PRAGMA application_id=0x4f4d5441", "PRAGMA user_version=1")
	s := openDB(t, path)
	write(t, s, active(0, 180), stopped(60, 120, span.Locked))
	assertRows(t, s, active(0, 60), stopped(60, 120, span.Locked), active(120, 180))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	fresh := openDB(t, ":memory:")
	var ddl string
	if err := fresh.db.QueryRow("SELECT sql FROM sqlite_schema WHERE name='spans'").Scan(&ddl); err != nil || ddl != testV1DDL {
		t.Fatalf("version 1 DDL changed: %v", err)
	}
	if _, err := fresh.db.Exec("PRAGMA user_version=2"); err != nil {
		t.Fatal(err)
	}
	if err := record.Write(t.Context(), fresh, nil); err != ErrIncompatible {
		t.Fatalf("empty batch skipped version check: %v", err)
	}
}

func TestBatchNeverInsertsMaskedIdentity(t *testing.T) {
	s := openDB(t, ":memory:")
	// Detect even a transient insert that a later secure deletion could hide.
	if _, err := s.db.Exec(`CREATE TEMP TRIGGER no_masked_input BEFORE INSERT ON spans
		WHEN NEW.domain='masked.example' BEGIN SELECT RAISE(ABORT,'masked'); END`); err != nil {
		t.Fatal(err)
	}
	masked := must(span.Foreground(span.Range{Start: 0, End: 60}, span.Active, span.Identity{App: "Browser", Domain: "masked.example", Category: span.Work}))
	pause := stopped(0, 60, span.Paused)
	write(t, s, masked, pause)
	assertRows(t, s, pause)
}

func TestRollbackAfterEarlierCandidate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "batch.sqlite")
	s := openDB(t, path)
	write(t, s, active(0, 600))
	before := contents(t, path)

	if _, err := s.db.Exec(`CREATE TEMP TRIGGER fail_second BEFORE INSERT ON spans
		WHEN NEW.stop_reason=2 BEGIN SELECT RAISE(ABORT,'synthetic fault'); END`); err != nil {
		t.Fatal(err)
	}
	if err := record.Write(t.Context(), s, []span.Span{stopped(60, 120, span.Paused), stopped(240, 300, span.Locked)}); err != ErrStorage {
		t.Fatalf("expected redacted write failure, got %v", err)
	}
	assertRows(t, s, active(0, 600))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, contents(t, path)) {
		t.Fatal("failed replacement changed the file")
	}
}

func TestRollbackWhileReplacingAnInterval(t *testing.T) {
	s := openDB(t, ":memory:")
	write(t, s, active(0, 600))
	// Force a failure after the original row has been removed and split.
	_, err := s.db.Exec(`CREATE TEMP TRIGGER simulate_fault BEFORE INSERT ON spans
		WHEN NEW.kind = 4 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	if err := record.Write(t.Context(), s, []span.Span{stopped(60, 120, span.Paused)}); err != ErrStorage {
		t.Fatal("expected redacted storage error")
	}
	assertRows(t, s, active(0, 600))
}
