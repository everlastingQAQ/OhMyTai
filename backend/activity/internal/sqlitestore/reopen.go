package sqlitestore

import (
	"context"
	"encoding/binary"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"ohmytai/backend/activity/internal/record"
)

var (
	ErrReplaced       = errors.New("database identity changed")
	ErrRecoveryNeeded = errors.New("database requires recovery")
)

func openMain(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && (!info.Mode().IsRegular() || info.Size() < 100) {
		return nil, ErrReplaced
	}
	if err != nil {
		return nil, ErrStorage
	}
	f, err := openIdentity(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrReplaced
	}
	if err != nil {
		return nil, ErrStorage
	}
	return f, nil
}

func currentID(path string) (fileID, error) {
	f, err := openMain(path)
	if err != nil {
		return fileID{}, err
	}
	id, err := identity(f)
	if f.Close() != nil {
		return fileID{}, ErrCloseFailed
	}
	return id, err
}

func (d *DB) validateMain(f *os.File) error {
	id, err := identity(f)
	if err != nil {
		return err
	}
	if !id.matches(d.id) {
		return ErrReplaced
	}
	var header [100]byte
	if _, err = f.ReadAt(header[:], 0); err != nil {
		return ErrStorage
	}
	if string(header[:16]) != "SQLite format 3\x00" || header[18] != 1 || header[19] != 1 ||
		binary.BigEndian.Uint32(header[60:64]) != schemaVersion || binary.BigEndian.Uint32(header[68:72]) != applicationID {
		return ErrReplaced
	}
	return nil
}

// Reopen runs exclusively after the old pool was closed. Never send a
// recovery candidate through first-open schema creation or legacy import.
// Every return before ownership transfer closes both candidate handles.
func (d *DB) Reopen(ctx context.Context, sameRules func() bool) (next *DB, err error) {
	if ctx.Err() != nil {
		return nil, ErrBusy
	}
	if d.path == ":memory:" {
		return nil, ErrReplaced
	}
	if err = checkSidecars(d.path); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ErrBusy
	}
	guard, err := openMain(d.path)
	if err != nil {
		return nil, err
	}
	var candidate *DB
	defer func() {
		if guard.Close() != nil {
			err = ErrCloseFailed
			next = nil
		}
		if candidate != nil && next == nil && candidate.Close() != nil {
			err = ErrCloseFailed
		}
	}()
	if err = d.validateMain(guard); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ErrBusy
	}
	// Escape literal %, # and query delimiters. Use /C:/... on Windows.
	path := filepath.ToSlash(d.path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&" + options}
	if err = checkSidecars(d.path); err != nil {
		return nil, err
	}
	candidate, err = connect(uri.String())
	if err != nil {
		return nil, err
	}
	candidate.path, candidate.id = d.path, d.id
	if ctx.Err() != nil {
		return nil, ErrBusy
	}
	a, err := candidate.Try(context.Background(), func(record.Editor) error { return nil }, true)
	if err != nil {
		if err == ErrIncompatible || a.Permanent() {
			return nil, ErrReplaced
		}
		return nil, err
	}
	if !a.Trusted {
		return nil, ErrUntrusted
	}
	if !sameRules() {
		return nil, ErrReplaced
	}
	if ctx.Err() != nil {
		return nil, ErrBusy
	}
	id, err := currentID(d.path)
	if err != nil {
		return nil, err
	}
	if !id.matches(d.id) {
		return nil, ErrReplaced
	}
	if err = checkSidecars(d.path); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ErrBusy
	}
	return candidate, nil
}
