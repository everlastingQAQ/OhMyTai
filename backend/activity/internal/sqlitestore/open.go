// Package sqlitestore owns the file, schema, and transaction boundaries of
// a single-device activity database.
package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"sync"
)

type DB struct {
	path      string
	id        fileID
	db        *sql.DB
	connector *singleConnector
	closeOnce sync.Once
	closeErr  error
}

var (
	ErrStorage      = errors.New("local database operation failed")
	ErrIncompatible = errors.New("incompatible local database")
)

const options = "_pragma=secure_delete(ON)&_busy_timeout=1000"

func Open(path string) (*DB, error) {
	path, err := databasePath(path)
	if err != nil {
		return nil, err
	}
	db, err := connect(path + "?" + options)
	if err != nil {
		return nil, ErrStorage
	}
	if err := prepareDatabase(db.db); err != nil {
		if closeErr := db.Close(); closeErr != nil {
			return nil, closeErr
		}
		return nil, err
	}
	db.path = path
	if path != ":memory:" {
		db.id, err = currentID(path)
		if err != nil {
			if closeErr := db.Close(); closeErr != nil {
				return nil, closeErr
			}
			return nil, err
		}
	}
	return db, nil
}

func (d *DB) Close() error {
	d.closeOnce.Do(func() { d.closeErr = d.closePool() })
	return d.closeErr
}

// Never pass driver diagnostics, paths, or row contents to the caller.
func storageError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return ErrStorage
}
