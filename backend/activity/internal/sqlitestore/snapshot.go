package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"ohmytai/backend/activity/internal/record"
)

// ErrNewer marks a database of ours written by a later format.
var ErrNewer = errors.New("database of a newer format")

// Summary describes a verified database. First and Last bound the recorded
// foreground time in Unix seconds; both are zero when there is none.
type Summary struct {
	Rows        int64
	First, Last int64
}

// Snapshot writes a consistent copy of the open database to dst, which must
// not exist. VACUUM INTO reads one snapshot of the source and never changes
// it. The caller must have exclusive use of the connection.
func (d *DB) Snapshot(dst string) error { return vacuumInto(d.db, dst) }

func vacuumInto(db *sql.DB, dst string) error {
	if !localPath(dst) {
		return ErrStorage
	}
	if _, err := os.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
		return ErrStorage
	}
	_, err := db.ExecContext(context.Background(), "VACUUM INTO ?", dst)
	if err == nil {
		return nil
	}
	_ = os.Remove(dst) // a partial copy of our own making
	var se *sqlite.Error
	if errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_FULL {
		return ErrFull
	}
	return ErrStorage
}

// SnapshotFile is Snapshot for a database nobody has open. It refuses what
// Open would: sidecars, WAL mode, a format that is not the current one.
func SnapshotFile(src, dst string) error {
	src, err := quietPath(src)
	if err != nil {
		return err
	}
	if _, err := header(src); err != nil {
		return err
	}
	return withFile(src, "ro", func(db *sql.DB) error { return vacuumInto(db, dst) })
}

func quietPath(path string) (string, error) {
	if path == ":memory:" || !localPath(path) {
		return "", ErrStorage
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", ErrStorage
	}
	if err := checkSidecars(path); err != nil {
		return "", err
	}
	return path, nil
}

// A new schemaVersion must keep the earlier ones readable here and in verify:
// the safety backup of the data is taken before it is converted.
//
// header reads the fixed part of the file: a database of ours in rollback
// journal mode. It says nothing about the rest of the file.
func header(path string) (version uint32, result error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, ErrStorage
	}
	if !info.Mode().IsRegular() || info.Size() < 100 {
		return 0, ErrIncompatible
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, ErrStorage
	}
	defer f.Close()
	var h [100]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return 0, ErrStorage
	}
	if string(h[:16]) != "SQLite format 3\x00" || binary.BigEndian.Uint32(h[68:72]) != applicationID {
		return 0, ErrIncompatible
	}
	// The version before the journal mode: a later one may use another.
	switch version = binary.BigEndian.Uint32(h[60:64]); {
	case version > schemaVersion:
		return version, ErrNewer
	case version != schemaVersion || h[18] != 1 || h[19] != 1:
		return version, ErrIncompatible
	}
	return version, nil
}

func fileURI(path, mode string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode + "&" + options}).String()
}

func withFile(path, mode string, use func(*sql.DB) error) (err error) {
	d, err := connect(fileURI(path, mode))
	if err != nil {
		return err
	}
	defer func() {
		if d.Close() != nil {
			err = ErrCloseFailed
		}
	}()
	return use(d.db)
}

// Newer reports whether path says it is a database of ours from a later
// format, whatever else is wrong or beside it. It only reads the header.
func Newer(path string) bool {
	_, err := header(path)
	return errors.Is(err, ErrNewer)
}

// Inspect verifies a database nobody has open, without writing to it: header,
// exact schema, SQLite's integrity check, every row, and no overlaps.
func Inspect(ctx context.Context, path string) (Summary, error) {
	var out Summary
	path, err := quietPath(path)
	if err != nil {
		return out, err
	}
	if _, err := header(path); err != nil {
		return out, err
	}
	err = withFile(path, "ro", func(db *sql.DB) error {
		var err error
		out, err = verify(ctx, db)
		return err
	})
	if err != nil {
		return Summary{}, err
	}
	return out, nil
}

func verify(ctx context.Context, db *sql.DB) (Summary, error) {
	var out Summary
	// A damaged file fails in whatever statement meets the damage first. A
	// file that is held, or a system that refuses, is not damage: whoever asks
	// may set a damaged one aside.
	fail := func(cause error) (Summary, error) {
		if err := ctx.Err(); err != nil {
			return Summary{}, err
		}
		if fromSystem(cause) {
			return Summary{}, ErrStorage
		}
		return Summary{}, ErrIncompatible
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return fail(err)
	}
	defer tx.Rollback()
	if format, err := identify(context.Background(), tx); err != nil || format != current {
		return fail(err)
	}
	var result string
	if err := tx.QueryRowContext(context.Background(), "PRAGMA integrity_check(1)").Scan(&result); err != nil || result != "ok" {
		// A page the system would not give is told in the row, not as an error.
		if refusedPage(result) {
			return Summary{}, ErrStorage
		}
		return fail(err)
	}
	rows, err := tx.QueryContext(context.Background(), "SELECT start_s,end_s,kind,stop_reason,app,domain,category FROM spans ORDER BY start_s")
	if err != nil {
		return fail(err)
	}
	if err := scan(ctx, rows, record.ErrInvalidHistory, nil); err != nil {
		return fail(rows.Err())
	}
	var first, last sql.NullInt64
	if err := tx.QueryRowContext(context.Background(), "SELECT count(*) FROM spans").Scan(&out.Rows); err != nil {
		return fail(err)
	}
	if err := tx.QueryRowContext(context.Background(), "SELECT min(start_s), max(end_s) FROM spans WHERE kind IN (1, 2, 3)").Scan(&first, &last); err != nil {
		return fail(err)
	}
	out.First, out.Last = first.Int64, last.Int64
	return out, nil
}

// fromSystem reports an SQLite failure that says nothing against the file.
func fromSystem(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && systemCode(se.Code())
}

// refusedPage reads the result code out of an integrity_check row that names
// one, as in "unable to get the page. error code=266".
func refusedPage(row string) bool {
	_, after, found := strings.Cut(row, "error code=")
	digits := len(after) - len(strings.TrimLeft(after, "0123456789"))
	code, err := strconv.Atoi(after[:digits])
	return found && err == nil && systemCode(code)
}

func systemCode(code int) bool {
	switch code & 0xff {
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED, sqlite3.SQLITE_PROTOCOL, sqlite3.SQLITE_NOMEM, sqlite3.SQLITE_INTERRUPT,
		sqlite3.SQLITE_IOERR, sqlite3.SQLITE_FULL, sqlite3.SQLITE_CANTOPEN, sqlite3.SQLITE_PERM, sqlite3.SQLITE_READONLY:
		return true
	}
	return false
}

// lstat is os.Lstat, replaced by a test that makes one name unreadable.
var lstat = os.Lstat

// Interrupted reports whether path is a database of ours that a stopped write
// left with a rollback journal: the only state Recover is for.
func Interrupted(path string) (bool, error) {
	if _, err := os.Lstat(path + "-journal"); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, ErrStorage
	}
	// A journal alone is not an interrupted database: there is none to bring back.
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := lstat(path + suffix); err == nil {
			return false, ErrIncompatible
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, ErrStorage
		}
	}
	if _, err := header(path); err != nil {
		return false, err
	}
	return true, nil
}

// unrecovered says why the first read failed: a full disk, another refusal of
// the system, or what is in the files.
func unrecovered(err error) error {
	var se *sqlite.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_FULL:
		return ErrFull
	case fromSystem(err):
		return ErrStorage
	}
	return ErrIncompatible
}

// Recover lets SQLite roll the journal beside path back and then verifies the
// result. It changes both files: give it a copy of the pair, never the
// originals. A journal SQLite does not call hot is removed from the copy.
func Recover(ctx context.Context, path string) (Summary, error) {
	if _, err := header(path); err != nil {
		return Summary{}, err
	}
	err := withFile(path, "rw", func(db *sql.DB) error {
		// The first read is what plays a hot journal back.
		var n int
		return unrecovered(db.QueryRowContext(context.Background(), "SELECT count(*) FROM sqlite_schema").Scan(&n))
	})
	if err != nil {
		return Summary{}, err
	}
	if err := os.Remove(path + "-journal"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Summary{}, ErrStorage
	}
	return Inspect(ctx, path)
}
