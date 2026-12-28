package appnames

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"

	"ohmytai/desktop/internal/settings"
)

// What became of the file when it was read.
const (
	StateOK = ""
	// StateReset: it could not be understood and was renamed, byte for byte.
	StateReset = "reset"
	// StateNewer: a later version wrote it. It stays, and nothing is written.
	StateNewer = "newer"
	// StateUnread: the system would not give it. It stays, and nothing is
	// written.
	StateUnread = "unread"
)

// Writable: a change may replace what is there.
func Writable(state string) bool { return state == StateOK || state == StateReset }

// Store reads and atomically replaces names.json.
type Store struct {
	Path string
	Now  func() time.Time
	// Write replaces a file atomically; nil: settings.WriteAtomic. Tests make
	// it fail.
	Write func(path string, data []byte) error
}

// Holds reports whether the file says d and nothing else.
func (s *Store) Holds(d Doc) bool {
	b, err := Read(s.Path)
	if err != nil {
		return false
	}
	if d.Empty() {
		return b == nil
	}
	want, err := d.Encode()
	return err == nil && bytes.Equal(b, want)
}

// Read returns the content of path, nil when there is no file.
func Read(path string) ([]byte, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, MaxBytes+1))
}

// Load never fails: whatever is wrong with the file, the program works, shows
// every name by itself and says by the state what happened.
func (s *Store) Load() (Doc, string) {
	b, err := Read(s.Path)
	if err != nil {
		return New(), StateUnread
	}
	if b == nil {
		return New(), StateOK
	}
	d, err := Parse(b)
	switch {
	case err == nil:
		return d, StateOK
	case errors.Is(err, ErrNewer):
		return New(), StateNewer
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	if _, err := settings.KeepAside(s.Path, now()); err != nil {
		return New(), StateUnread
	}
	return New(), StateReset
}

// SetAside copies a file that this program cannot read, before something else
// takes its place. A missing or a readable one needs no copy.
func SetAside(path string, now time.Time) error {
	b, err := Read(path)
	if err != nil || b == nil {
		return err
	}
	if _, err := Parse(b); err == nil {
		return nil
	}
	f, err := os.OpenFile(path+".bad-"+now.UTC().Format("20060102T150405.000000000Z"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Sync(), f.Close())
}

// Save replaces the file with d; an empty one has no file. It returns how to
// put the old state back.
func (s *Store) Save(d Doc) (undo func(), err error) {
	undo = func() {}
	old, err := Read(s.Path)
	if err != nil {
		return undo, err
	}
	back := func() {
		if old == nil {
			_ = os.Remove(s.Path)
		} else {
			_ = settings.WriteAtomic(s.Path, old)
		}
	}
	if d.Empty() {
		if err := os.Remove(s.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return undo, err
		}
		return back, nil
	}
	b, err := d.Encode()
	if err != nil {
		return undo, err
	}
	if bytes.Equal(old, b) {
		return undo, nil
	}
	write := s.Write
	if write == nil {
		write = settings.WriteAtomic
	}
	if err := write(s.Path, b); err != nil {
		return undo, err
	}
	return back, nil
}
