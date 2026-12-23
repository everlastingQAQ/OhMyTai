package sqlitestore

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// The writer stays idle while we copy the synthetic main file and journals.
// Only the copy is passed to Open until the writer has been closed.
func checkJournalCopy(t *testing.T, src string, suffixes ...string) {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "snapshot #1+%20.sqlite")
	for _, ext := range append([]string{""}, suffixes...) {
		data := contents(t, src+ext)
		if len(data) == 0 {
			t.Fatal("empty synthetic database or journal")
		}
		if err := os.WriteFile(dst+ext, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	rejectUnchanged(t, dst)
}

func TestRejectWALWithoutCheckpoint(t *testing.T) {
	for _, name := range []string{"foreign", "future"} {
		t.Run(name, func(t *testing.T) {
			src := filepath.Join(t.TempDir(), "writer.sqlite")
			change := "CREATE TABLE foreign_data(x INTEGER)"
			if name == "future" {
				s := openDB(t, src)
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
				change = "PRAGMA user_version=2"
			}
			db, err := sql.Open("sqlite", src)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			for _, stmt := range []string{"PRAGMA journal_mode=WAL", "PRAGMA wal_autocheckpoint=0", change} {
				if _, err := db.Exec(stmt); err != nil {
					t.Fatal(err)
				}
			}
			if name == "future" {
				// The committed v2 is only in WAL. The main header still says v1.
				var version int
				if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 2 ||
					!bytes.Equal(contents(t, src)[60:64], []byte{0, 0, 0, 1}) {
					t.Fatal("expected the new version to exist only in WAL")
				}
			}
			t.Run("without-shm", func(t *testing.T) { checkJournalCopy(t, src, "-wal") })
			t.Run("with-shm", func(t *testing.T) { checkJournalCopy(t, src, "-wal", "-shm") })
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			// The closed main file still has WAL read/write versions, but there
			// is no WAL file to detect by name.
			t.Run("closed", func(t *testing.T) { checkJournalCopy(t, src) })
		})
	}
}

func TestRejectJournalEvenWithoutMainFile(t *testing.T) {
	for _, ext := range []string{"-wal", "-shm", "-journal"} {
		t.Run(ext, func(t *testing.T) {
			t.Chdir(t.TempDir())
			const path = "local.sqlite"
			if err := os.WriteFile(path+ext, []byte("pending"), 0600); err != nil {
				t.Fatal(err)
			}
			rejectUnchanged(t, path)
			// Even empty sidecars beside a valid rollback-mode header are
			// outside the closed, single-owner file format.
			main := filepath.Join(t.TempDir(), "valid.sqlite")
			s := openDB(t, main)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(main+ext, nil, 0600); err != nil {
				t.Fatal(err)
			}
			rejectUnchanged(t, main)
		})
	}
}

func TestRefusePendingRollbackBeforeSQLiteRecovery(t *testing.T) {
	path := syntheticDB(t, "CREATE TABLE sample(x BLOB)")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA cache_size=2; PRAGMA synchronous=FULL"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Force uncommitted pages to spill, leaving the detached copy in need
	// of rollback. A schema query on that copy could already recover it.
	if _, err := tx.Exec("INSERT INTO sample VALUES(zeroblob(65536))"); err != nil {
		t.Fatal(err)
	}
	journal := contents(t, path+"-journal")
	if !bytes.HasPrefix(journal, []byte{0xd9, 0xd5, 0x05, 0xf9, 0x20, 0xa1, 0x63, 0xd7}) {
		t.Fatal("rollback journal fixture did not spill")
	}
	checkJournalCopy(t, path, "-journal")
}

func TestRefuseLinkedMainFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.sqlite")
	if err := openDB(t, path).Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+"-journal", []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := path + ".link"
	if err := os.Symlink(path, alias); err != nil {
		t.Skip("symlinks unavailable")
	}
	rejectUnchanged(t, alias)
}

func TestCheckResolvedParentBeforeCreatingFile(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "target", "child")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(child, link); err != nil {
		t.Skip("symlinks unavailable")
	}
	if err := os.WriteFile(filepath.Join(dir, "target", "new.sqlite-wal"), []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	// Lexically cleaning link/.. before resolving it would check the wrong directory.
	sep := string(filepath.Separator)
	if _, err := databasePath(link + sep + ".." + sep + "new.sqlite"); err != ErrIncompatible {
		t.Fatal("missed orphan WAL in the resolved directory")
	}
}

func TestCleanReopenAndRejectClosedWALMode(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "local #1+%20.sqlite"
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	s := openDB(t, path)
	write(t, s, active(0, 60))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openDB(t, path)
	assertRows(t, s, active(0, 60))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	rejectUnchanged(t, path)
}
