package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
)

const (
	applicationID = 0x4f4d5441 // "OMTA"
	schemaVersion = 1

	// SQLite stores CREATE TABLE without IF NOT EXISTS. Match the exact,
	// single-table e4a31c9 schema, including its STRICT and privacy checks.
	columns = `CREATE TABLE spans (
	start_s INTEGER PRIMARY KEY,
	end_s INTEGER NOT NULL CHECK (end_s > start_s),
	kind INTEGER NOT NULL CHECK (kind BETWEEN 0 AND 4),
	app TEXT NOT NULL,
	domain TEXT NOT NULL,
	category TEXT NOT NULL`
	constraints = `,
	CHECK (kind IN (1, 2, 3) OR (app = '' AND domain = '' AND category = ''))
) STRICT`
	legacySchema = columns + constraints
	stopColumn   = "stop_reason INTEGER NOT NULL DEFAULT 0 CHECK (stop_reason BETWEEN 0 AND 5 AND (kind = 4 OR stop_reason = 0))"
	schema       = columns + ", " + stopColumn + constraints
)

type dbFormat uint8

const (
	incompatible dbFormat = iota
	empty
	legacy
	current
)

// identify does no writes. A nonempty SQLite file with no objects is not a
// fresh database, and matching column names alone do not prove compatibility.
func identify(ctx context.Context, tx *sql.Tx) (dbFormat, error) {
	var id, version, objects int
	var ddl string
	if err := tx.QueryRowContext(ctx, "PRAGMA application_id").Scan(&id); err != nil {
		return incompatible, err
	}
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return incompatible, err
	}
	unmarked := id == 0 && version == 0
	if !unmarked && (id != applicationID || version != schemaVersion) {
		return incompatible, nil
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*), coalesce(max(CASE WHEN type='table' AND name='spans'
		AND tbl_name='spans' THEN sql END), '') FROM sqlite_schema`).Scan(&objects, &ddl); err != nil {
		return incompatible, err
	}
	if !unmarked {
		if objects == 1 && ddl == schema {
			return current, nil
		}
		return incompatible, nil
	}
	if objects == 1 && ddl == legacySchema {
		return legacy, nil
	}
	if objects == 0 {
		var pages int
		if err := tx.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
			return incompatible, err
		}
		if pages == 0 {
			return empty, nil
		}
	}
	return incompatible, nil
}

func prepareDatabase(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return ErrStorage
	}
	defer tx.Rollback()
	format, err := identify(context.Background(), tx)
	if err != nil {
		return ErrStorage
	}
	switch format {
	case current:
		// This transaction is read-only, but the pool will be reused.
		// Never hand an unsettled connection to the caller.
		if tx.Rollback() != nil {
			return ErrUntrusted
		}
		return nil
	case empty:
		if _, err := tx.Exec(schema); err != nil {
			return ErrStorage
		}
	case legacy:
		// The zero default means an unknown historical cause on kind=4.
		// ALTER, validation and stamping are one rollback unit.
		if _, err := tx.Exec("ALTER TABLE spans ADD COLUMN " + stopColumn); err != nil {
			return ErrStorage
		}
		if err := validateLegacy(tx); err != nil {
			return err
		}
	default:
		return ErrIncompatible
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA application_id=%d; PRAGMA user_version=%d", applicationID, schemaVersion)); err != nil {
		return ErrStorage
	}
	if format, err := identify(context.Background(), tx); err != nil || format != current {
		return ErrStorage
	}
	if err := tx.Commit(); err != nil {
		return ErrStorage
	}
	return nil
}

func validateLegacy(tx *sql.Tx) error {
	rows, err := tx.Query("SELECT start_s,end_s,kind,stop_reason,app,domain,category FROM spans ORDER BY start_s")
	if err != nil {
		return ErrStorage
	}
	return scan(context.Background(), rows, ErrIncompatible, nil)
}
