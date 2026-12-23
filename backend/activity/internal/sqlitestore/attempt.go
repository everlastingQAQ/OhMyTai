package sqlitestore

import (
	"context"
	"errors"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	ErrBusy      = errors.New("database busy")
	ErrFull      = errors.New("database full")
	ErrPermanent = errors.New("permanent database failure")
)

type Outcome uint8

const (
	NotStarted Outcome = iota
	CleanRollback
	RollbackFailed
	CommitUnknown
	Committed
)

type Stage string

const (
	Gate      Stage = "gate"
	Begin     Stage = "begin"
	Statement Stage = "statement"
	Commit    Stage = "commit"
)

// Code is the SQLite primary result code, or zero for non-SQLite errors.
// Trusted is independent of whether the batch crossed the commit point.
type Attempt struct {
	Outcome Outcome
	Stage   Stage
	Code    int
	Trusted bool
}

func (a Attempt) Busy() bool { return a.Code == sqlite3.SQLITE_BUSY || a.Code == sqlite3.SQLITE_LOCKED }
func (a Attempt) Permanent() bool {
	switch a.Code {
	case sqlite3.SQLITE_CORRUPT, sqlite3.SQLITE_NOTADB, sqlite3.SQLITE_READONLY,
		sqlite3.SQLITE_PERM, sqlite3.SQLITE_AUTH, sqlite3.SQLITE_CANTOPEN,
		sqlite3.SQLITE_MISUSE, sqlite3.SQLITE_CONSTRAINT, sqlite3.SQLITE_SCHEMA:
		return true
	}
	return false
}

func code(err error) int {
	var e *sqlite.Error
	if errors.As(err, &e) {
		return e.Code() & 255
	}
	return 0
}
func (a *Attempt) failure(ctx context.Context, err error) error {
	a.Code = code(err)
	if errors.Is(err, ErrUntrusted) {
		return ErrUntrusted
	}
	if a.Busy() {
		return ErrBusy
	}
	if a.Code == sqlite3.SQLITE_FULL {
		return ErrFull
	}
	return storageError(ctx)
}

// On this driver and rollback-journal schema, plain BUSY from COMMIT
// means the upgrade to EXCLUSIVE failed before the commit point. Never
// extend this inference to LOCKED, bad connections or generic I/O errors.
func (a *Attempt) commitError(err error) error {
	a.Outcome = CommitUnknown
	if e, ok := err.(*sqlite.Error); ok && e.Code() == sqlite3.SQLITE_BUSY {
		a.Outcome = RollbackFailed
	}
	return a.failure(context.Background(), err)
}
