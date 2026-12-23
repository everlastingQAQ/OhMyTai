package sqlitestore

import (
	"database/sql/driver"
	"errors"
	"testing"
)

type closeFault struct{ sqliteConn }

func (c closeFault) Close() error {
	if err := c.sqliteConn.Close(); err != nil {
		return err
	}
	return errors.New("private diagnostic")
}

func TestSinglePhysicalConnection(t *testing.T) {
	for _, fail := range []bool{false, true} {
		d, err := Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		for pragma, want := range map[string]int{"secure_delete": 1, "busy_timeout": 1000} {
			var n int
			if err = d.db.QueryRow("PRAGMA " + pragma).Scan(&n); err != nil || n != want {
				t.Fatal(pragma, n, err)
			}
		}
		conn, err := d.db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		err = conn.Raw(func(raw any) error {
			tracked := raw.(*trackedConn)
			if tracked.Unwrap() == nil {
				t.Fatal("lost driver")
			}
			if fail {
				tracked.sqliteConn = closeFault{tracked.sqliteConn}
			}
			return driver.ErrBadConn
		})
		if err != driver.ErrBadConn || d.Trusted() {
			t.Fatal(err)
		}
		if err = d.db.Ping(); err != ErrUntrusted {
			t.Fatal("reconnected", err)
		}
		want := error(nil)
		if fail {
			want = ErrCloseFailed
		}
		if err = d.Close(); err != want || d.Close() != want || d.connector.closes.Load() != 1 || d.db.Stats().OpenConnections != 0 {
			t.Fatal("lost close evidence", err)
		}
	}
}
