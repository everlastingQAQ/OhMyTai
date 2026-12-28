package websites

import (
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
	// StateReset: it could not be understood and was renamed.
	StateReset = "reset"
	// StateNewer: a later version wrote it. It stays, and nothing is written.
	StateNewer = "newer"
	// StateUnread: the system would not give it. It stays.
	StateUnread = "unread"
)

// Writable: a change may replace what is there.
func Writable(state string) bool { return state == StateOK || state == StateReset }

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

// Load never fails: a file that cannot be used leaves the feature off and the
// state says why.
func Load(path string, now time.Time) (Doc, string) {
	b, err := Read(path)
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
	if _, err := settings.KeepAside(path, now); err != nil {
		return New(), StateUnread
	}
	return New(), StateReset
}

// Save replaces the file.
func Save(path string, d Doc) error {
	b, err := d.Encode()
	if err != nil {
		return err
	}
	return settings.WriteAtomic(path, b)
}
