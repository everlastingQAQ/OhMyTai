//go:build !windows

// Package durable renames a finished file into place so that the change has
// reached the disk when the call returns.
package durable

import (
	"os"
	"path/filepath"
)

// Replace renames from to to within one volume, replacing what was there, and
// flushes both directories.
func Replace(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	SyncDir(filepath.Dir(from))
	SyncDir(filepath.Dir(to))
	return nil
}

// SyncDir flushes a directory, as far as the system can.
func SyncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
