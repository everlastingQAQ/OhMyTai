package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"modernc.org/sqlite/vfs"

	"ohmytai/backend/activity/internal/span"
)

// refusing is a file system on which the read that starts at one offset fails.
type refusing struct {
	files fstest.MapFS
	at    int64
}

func (r refusing) Open(name string) (fs.File, error) {
	f, err := r.files.Open(name)
	if err != nil {
		return nil, err
	}
	return refused{f, r.at}, nil
}

type refused struct {
	fs.File
	at int64
}

func (f refused) Seek(offset int64, whence int) (int64, error) {
	return f.File.(io.Seeker).Seek(offset, whence)
}

func (f refused) Read(p []byte) (int, error) {
	if pos, err := f.Seek(0, io.SeekCurrent); err != nil || pos == f.at {
		return 0, errors.New("the system will not give this page")
	}
	return f.File.Read(p)
}

// integrity_check reports a page it cannot fetch as a row of its answer, not
// as an error. That is the system's doing, not damage.
func TestPageTheSystemRefusesIsNotDamage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	db := openDB(t, path)
	var many []span.Span
	for i := range int64(2000) {
		many = append(many, active(1000+i*2, 1001+i*2))
	}
	write(t, db, many...)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const page = 4096
	check := func(at int64) error {
		t.Helper()
		name, registered, err := vfs.New(refusing{fstest.MapFS{"db": {Data: data}}, at})
		if err != nil {
			t.Fatal(err)
		}
		defer registered.Close()
		reader, err := sql.Open("sqlite", "file:db?mode=ro&vfs="+name)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		_, err = verify(context.Background(), reader)
		return err
	}
	if err := check(-1); err != nil {
		t.Fatal("with every page given:", err)
	}
	// The last page holds rows, and nothing reads it before the check.
	if err := check(int64(len(data) - page)); !errors.Is(err, ErrStorage) {
		t.Fatal("a page refused:", err)
	}
	// What is wrong in a page is still damage.
	clear(data[len(data)-page : len(data)-page+200])
	if err := check(-1); !errors.Is(err, ErrIncompatible) {
		t.Fatal("a page overwritten:", err)
	}
}

func TestSidecarThatCannotBeLookedAtIsNotDamage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	if err := openDB(t, path).Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+"-journal", []byte("left"), 0o600); err != nil {
		t.Fatal(err)
	}
	real := lstat
	t.Cleanup(func() { lstat = real })
	for _, suffix := range []string{"-wal", "-shm"} {
		lstat = func(name string) (fs.FileInfo, error) {
			if name == path+suffix {
				return nil, &fs.PathError{Op: "lstat", Path: name, Err: fs.ErrPermission}
			}
			return real(name)
		}
		if needed, err := Interrupted(path); needed || !errors.Is(err, ErrStorage) {
			t.Fatal(suffix, needed, err)
		}
	}
}

func TestFullDiskIsToldApart(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA max_page_count=1; CREATE TABLE t(a)")
	if got := unrecovered(err); got != ErrFull {
		t.Fatal(err, got)
	}
}
