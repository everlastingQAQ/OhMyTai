package sqlitestore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync/atomic"
	"time"

	"modernc.org/sqlite"
)

var (
	ErrUntrusted   = errors.New("database connection state unproven")
	ErrCloseFailed = errors.New("database close not proven")
)

// A pool size of one does not prevent database/sql from silently replacing a
// discarded connection. Each generation gets exactly one chance to open.
type singleConnector struct {
	driver.Connector
	claimed, opened, closeFailed atomic.Bool
	closes                       atomic.Int32
}

type sqliteConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
}

type trackedConn struct {
	sqliteConn
	owner *singleConnector
}

func (c *singleConnector) Connect(ctx context.Context) (driver.Conn, error) {
	if !c.claimed.CompareAndSwap(false, true) {
		return nil, ErrUntrusted
	}
	raw, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	c.opened.Store(true)
	conn, ok := raw.(sqliteConn)
	if !ok {
		c.recordClose(raw.Close())
		return nil, ErrUntrusted
	}
	return &trackedConn{conn, c}, nil
}
func (c *trackedConn) Unwrap() driver.Conn { return c.sqliteConn }
func (c *trackedConn) Close() error {
	err := c.sqliteConn.Close()
	c.owner.recordClose(err)
	return err
}
func (c *singleConnector) recordClose(err error) {
	if err != nil {
		c.closeFailed.Store(true)
	}
	c.closes.Add(1)
}

func connect(dsn string) (*DB, error) {
	base, err := sqlite.NewConnector(dsn)
	if err != nil {
		return nil, ErrStorage
	}
	connector := &singleConnector{Connector: base}
	pool := sql.OpenDB(connector)
	pool.SetMaxOpenConns(1)
	return &DB{db: pool, connector: connector}, nil
}

func (d *DB) InUse() int    { return d.db.Stats().InUse }
func (d *DB) Trusted() bool { return d.connector.closes.Load() == 0 }

// Called under exclusive ownership. database/sql may still be cleaning up a
// canceled operation, and can swallow a driver close error on that path.
func (d *DB) closePool() error {
	for d.InUse() != 0 {
		time.Sleep(time.Millisecond)
	}
	err := d.db.Close()
	c := d.connector
	if err != nil || d.db.Stats().OpenConnections != 0 || c.closeFailed.Load() || c.opened.Load() && c.closes.Load() != 1 {
		return ErrCloseFailed
	}
	return nil
}
