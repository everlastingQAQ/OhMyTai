package activity

import (
	"context"
	"time"

	"ohmytai/backend/activity/internal/sqlitestore"
)

// ErrNewer marks a database written by a later version of the application.
var ErrNewer = sqlitestore.ErrNewer

// Newer reports whether path says it was written by a later version.
func Newer(path string) bool { return sqlitestore.Newer(path) }

// Summary describes a verified database file. First and Last bound its
// recorded foreground time; both are zero when there is none.
type Summary struct {
	Rows        int64
	First, Last time.Time
}

// Snapshot writes a consistent copy of the database to dst, which must not
// exist. It takes a read's place in the gate: writes wait for the copy.
func (s *Store) Snapshot(ctx context.Context, dst string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.gate.enter(ctx, "read", nil); err != nil {
		return err
	}
	trusted := true
	defer func() { s.gate.leave(unchanged, trusted) }()
	err := s.gate.db.Snapshot(dst)
	trusted = s.gate.db.Trusted()
	return publicError(err)
}

// SnapshotFile is Snapshot for a database that no Store has open.
func SnapshotFile(src, dst string) error { return publicError(sqlitestore.SnapshotFile(src, dst)) }

// Inspect verifies a database file that no Store has open, without writing to
// it: format, integrity, every row and no overlaps.
func Inspect(ctx context.Context, path string) (Summary, error) {
	return summary(sqlitestore.Inspect(ctx, path))
}

// Interrupted reports whether a stopped write left path with a rollback
// journal that Recover can be tried on. ErrIncompatible: it has one, but is
// not a database Recover may touch.
func Interrupted(path string) (bool, error) {
	ok, err := sqlitestore.Interrupted(path)
	return ok, publicError(err)
}

// Recover rolls the journal beside path back and verifies the result. It
// changes the files: pass a copy.
func Recover(ctx context.Context, path string) (Summary, error) {
	return summary(sqlitestore.Recover(ctx, path))
}

func summary(v sqlitestore.Summary, err error) (Summary, error) {
	if err != nil {
		return Summary{}, publicError(err)
	}
	out := Summary{Rows: v.Rows}
	if v.Last > 0 {
		out.First, out.Last = time.Unix(v.First, 0).UTC(), time.Unix(v.Last, 0).UTC()
	}
	return out, nil
}
