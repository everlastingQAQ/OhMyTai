//go:build windows

// Package durable renames a finished file into place so that the change has
// reached the disk when the call returns.
package durable

import "golang.org/x/sys/windows"

// Replace renames from to to within one volume, replacing what was there.
// MoveFileEx with WRITE_THROUGH returns once the move is on disk.
func Replace(from, to string) error {
	f, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	t, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(f, t, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

// SyncDir does nothing: Windows has no flush for a directory.
func SyncDir(string) {}
