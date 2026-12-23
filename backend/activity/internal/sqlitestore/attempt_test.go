package sqlitestore

import (
	"context"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

type txFault struct{ sqliteConn }

func (c txFault) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.sqliteConn.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return failingTx{tx}, nil
}

type failingTx struct{ driver.Tx }

func (tx failingTx) Commit() error {
	if err := tx.Tx.Commit(); err != nil {
		return err
	}
	return errors.New("synthetic error after commit")
}
func (tx failingTx) Rollback() error { return errors.New("synthetic error before rollback") }

func injectTxFault(t *testing.T, d *DB) {
	t.Helper()
	c, err := d.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	err = c.Raw(func(raw any) error {
		v := raw.(*trackedConn)
		v.sqliteConn = txFault{v.sqliteConn}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTransactionFaults(t *testing.T) {
	for _, commit := range []bool{false, true} {
		d := openDB(t, ":memory:")
		injectTxFault(t, d)
		a, err := d.Try(t.Context(), func(e record.Editor) error {
			if err := e.Replace(t.Context(), record.Change{Put: []span.Span{active(1, 2)}}); err != nil {
				return err
			}
			if !commit {
				return ErrStorage
			}
			return nil
		}, false)
		if err != ErrStorage || a.Trusted {
			t.Fatal(a, err)
		}
		if commit && (a.Outcome != CommitUnknown || a.Stage != Commit) || !commit && (a.Outcome != RollbackFailed || a.Stage != Statement) {
			t.Fatal(a)
		}
		if err = d.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDiscardedConnectionDoesNotRecoverJournal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	d := openDB(t, path)
	c, err := d.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Raw(func(any) error { return driver.ErrBadConn }); err != driver.ErrBadConn {
		t.Fatal(err)
	}
	if err = os.WriteFile(path+"-journal", []byte("protected"), 0600); err != nil {
		t.Fatal(err)
	}
	before := fileSet(t, dir)
	a, err := d.Try(t.Context(), func(record.Editor) error { t.Fatal("unexpected new transaction"); return nil }, false)
	if err != ErrUntrusted || a.Trusted || a.Stage != Begin || a.Outcome != NotStarted {
		t.Fatal(a, err)
	}
	if err = d.Close(); err != nil || d.connector.closes.Load() != 1 {
		t.Fatal("uncertain retirement", err)
	}
	if next, err := d.Reopen(t.Context(), func() bool { return true }); err != ErrRecoveryNeeded || next != nil {
		t.Fatal("opened using a discarded connection", err)
	}
	if !reflect.DeepEqual(before, fileSet(t, dir)) {
		t.Fatal("journal or database modified")
	}
	checkReleased(t, dir)
}

func TestCurrentDatabaseRequiresCleanRollback(t *testing.T) {
	d := openDB(t, ":memory:")
	injectTxFault(t, d)
	if err := prepareDatabase(d.db); err != ErrUntrusted {
		t.Fatal("published a connection with an unsettled transaction", err)
	}
}
