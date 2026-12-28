// Package outfile writes a file the user keeps, whole or not at all: the data
// goes to a temporary file beside the target and takes its name only once it
// is complete and on disk. Until then an existing target stays as it was.
package outfile

import (
	"os"
	"path/filepath"
	"regexp"

	"ohmytai/desktop/internal/durable"
)

// File is a file being written. Commit or Discard ends it.
type File struct {
	*os.File
	target string
	done   bool
}

// The temporary files' names: what os.CreateTemp makes of the pattern.
var temporary = regexp.MustCompile(`^\.ohmytai-\d+\.tmp$`)

// sweep removes what a stopped write left in dir, which holds the user's
// records. It only looks at the one directory about to be written to, and only
// removes plain files with exactly our names. One still being written by
// another program is held open, which keeps Windows from removing it.
func sweep(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Type().IsRegular() && temporary.MatchString(e.Name()) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// Create starts a file that is to be called target.
func Create(target string) (*File, error) {
	sweep(filepath.Dir(target))
	f, err := os.CreateTemp(filepath.Dir(target), ".ohmytai-*.tmp")
	if err != nil {
		return nil, err
	}
	return &File{File: f, target: target}, nil
}

// Commit gives the finished file its name, replacing what had it.
func (f *File) Commit() error {
	if err := f.Sync(); err != nil {
		f.Discard()
		return err
	}
	if err := f.Close(); err != nil {
		f.Discard()
		return err
	}
	if err := durable.Replace(f.Name(), f.target); err != nil {
		f.Discard()
		return err
	}
	f.done = true
	return nil
}

// Discard removes the unfinished file. After Commit it does nothing.
func (f *File) Discard() {
	if f.done {
		return
	}
	f.done = true
	_ = f.Close()
	_ = os.Remove(f.Name())
}

// Full reports that the disk had no room.
func Full(err error) bool { return platformFull(err) }
