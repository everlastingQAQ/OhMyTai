package sqlitestore

import (
	"bytes"
	"database/sql"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

// Frozen writer DDL from e4a31c9, independent of the new schema constants.
const testE4DDL = `CREATE TABLE IF NOT EXISTS spans (
	start_s INTEGER PRIMARY KEY,
	end_s INTEGER NOT NULL CHECK (end_s > start_s),
	kind INTEGER NOT NULL CHECK (kind BETWEEN 0 AND 4),
	app TEXT NOT NULL,
	domain TEXT NOT NULL,
	category TEXT NOT NULL,
	CHECK (kind IN (1, 2, 3) OR (app = '' AND domain = '' AND category = ''))
) STRICT`

func syntheticDB(t *testing.T, statements ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func contents(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func rejectUnchanged(t *testing.T, path string) {
	t.Helper()
	// Only used with isolated synthetic fixtures. Check the entire directory
	// so a missing sidecar or a newly created file cannot pass unnoticed.
	snapshot := func() map[string][]byte {
		dir := filepath.Dir(path)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		files := make(map[string][]byte, len(entries))
		for _, entry := range entries {
			files[entry.Name()] = contents(t, filepath.Join(dir, entry.Name()))
		}
		return files
	}
	before := snapshot()
	if s, err := Open(path); err != ErrIncompatible {
		if s != nil {
			s.Close()
		}
		t.Fatalf("expected incompatible database, got %v", err)
	}
	if !maps.EqualFunc(before, snapshot(), bytes.Equal) {
		t.Fatal("rejection changed the file set or its contents")
	}
}

func TestLegacyUpgradeAndReopen(t *testing.T) {
	path := syntheticDB(t, testE4DDL)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO spans VALUES
		(?1,?2,3,'Editor','','work'),
		(?2,?3,4,'','',''),
		(?3,?4,2,'Browser','video.example','entertainment'),
		(?4,?5,1,'Editor','','work'),
		(?5,?6,0,'','','')`, 0, 60, 120, 180, 479, 480)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s := openDB(t, path)
		var id, version int
		if err := s.db.QueryRow("PRAGMA application_id").Scan(&id); err != nil || id != 0x4f4d5441 {
			t.Fatal("application id missing")
		}
		if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 1 {
			t.Fatal("wrong schema version")
		}

		assertRows(t, s, active(0, 60), stopped(60, 120, span.LegacyStop),
			must(span.Foreground(span.Range{Start: 120, End: 180}, span.Video, span.Identity{App: "Browser", Domain: "video.example", Category: span.Entertainment})),
			must(span.Foreground(span.Range{Start: 180, End: 479}, span.Idle, span.Identity{App: "Editor", Category: span.Work})),
			must(span.Background(span.Range{Start: 479, End: 480})))
		write(t, s, active(60, 120))
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRejectForeignOrModifiedDatabase(t *testing.T) {
	for _, tc := range []struct{ name, ddl string }{
		{"future without tables", "PRAGMA user_version=77"},
		{"unrelated table", "CREATE TABLE foreign_data(id INTEGER)"},
		{"unmarked lookalike", "CREATE TABLE spans(start_s INTEGER PRIMARY KEY, end_s INTEGER, kind INTEGER, app TEXT, domain TEXT, category TEXT)"},
		{"extra table", testE4DDL + "; CREATE TABLE unrelated(x INTEGER)"},
		{"foreign identity", testE4DDL + "; PRAGMA application_id=42"},
		{"unsupported version", testE4DDL + "; PRAGMA user_version=77"},
		{"unmarked new schema", schema},
		{"foreign empty SQLite file", "PRAGMA user_version=0"},
	} {
		t.Run(tc.name, func(t *testing.T) { rejectUnchanged(t, syntheticDB(t, tc.ddl)) })
	}
}

func TestRefuseSchemaChangeBeforeWriteAndOnOpen(t *testing.T) {
	for _, query := range []string{"PRAGMA user_version=77", "PRAGMA application_id=42", "ALTER TABLE spans RENAME COLUMN kind TO state_v2", "CREATE TABLE unrelated(x INTEGER)"} {
		path := filepath.Join(t.TempDir(), "db.sqlite")
		s := openDB(t, path)
		write(t, s, active(0, 60))
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
		before := contents(t, path)
		if err := record.Write(t.Context(), s, []span.Span{active(60, 120)}); err != ErrIncompatible {
			t.Fatalf("bad schema not detected before write: %v", err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, contents(t, path)) {
			t.Fatal("refused write modified database")
		}
		rejectUnchanged(t, path)
	}
}

func TestLegacyValidationRollsBack(t *testing.T) {
	for _, rows := range []string{
		"(0,60,3,'Editor','','work'), (59,61,4,'','','')",
		"(0,86401,4,'','','')",
		"(0,60,3,'Editor','host.example/path','work')",
		"(0,60,2,'Browser','video.example','unrecognized')",
		"(0,60,1,'','','other')",
	} {
		path := syntheticDB(t, testE4DDL, "INSERT INTO spans VALUES "+rows)
		rejectUnchanged(t, path)
	}
}
