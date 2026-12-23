package sqlitestore

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Check Windows path separators even on other hosts. This is a syntactic
// guard only: callers must still select a trusted local directory.
func localPath(path string) bool {
	if path == "" || strings.ContainsAny(path, "?\x00") || strings.HasPrefix(strings.ToLower(path), "file:") {
		return false
	}
	separator := func(c byte) bool { return c == '/' || c == '\\' }
	return len(path) < 2 || !(separator(path[0]) && separator(path[1]))
}

// databasePath checks a quiescent file set before SQLite can recover a hot
// journal, checkpoint a WAL or create a missing main file. Use the exact same
// absolute path for these checks and the driver, including later reconnects.
func databasePath(path string) (string, error) {
	if path == ":memory:" {
		return path, nil
	}
	if !localPath(path) {
		return "", ErrStorage
	}
	dir, name := filepath.Split(path)
	if !filepath.IsLocal(name) || name == "." || (runtime.GOOS == "windows" && strings.TrimRight(name, " .") != name) {
		return "", ErrStorage
	}
	if dir == "" {
		dir = "."
	}
	// Resolve the directory before cleaning "..". Do not follow a link at
	// the database filename, which could select a different set of journals.
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", ErrStorage
	}
	dir, err = filepath.Abs(dir)
	if err != nil || !localPath(dir) {
		return "", ErrStorage
	}
	path = filepath.Join(dir, name)
	if err := checkSidecars(path); err != nil {
		if err == ErrRecoveryNeeded {
			return "", ErrIncompatible
		}
		return "", err
	}
	return path, checkMainFile(path)
}

func checkSidecars(path string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(path + suffix); err == nil {
			return ErrRecoveryNeeded
		} else if !errors.Is(err, os.ErrNotExist) {
			return ErrStorage
		}
	}
	return nil
}

// A cleanly closed WAL-mode database can have no sidecars. SQLite's header
// bytes 18 and 19 must both signal rollback journaling (1). Only inspect a
// file while it is closed by all other users, including this process.
func checkMainFile(path string) (result error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return ErrStorage
	}
	if !info.Mode().IsRegular() {
		return ErrIncompatible
	}
	if info.Size() == 0 {
		return nil
	}
	var header [20]byte
	if info.Size() < int64(len(header)) {
		return ErrIncompatible
	}
	f, err := os.Open(path)
	if err != nil {
		return ErrStorage
	}
	defer func() {
		if f.Close() != nil {
			result = ErrCloseFailed
		}
	}()
	if _, err := f.ReadAt(header[:], 0); err != nil {
		return ErrStorage
	}
	if string(header[:16]) != "SQLite format 3\x00" || header[18] != 1 || header[19] != 1 {
		return ErrIncompatible
	}
	return nil
}
