// Package correctionfile owns corrections.json: the corrections the user made
// by hand, kept beside the records and never written into them. The rules of
// what a correction does are the backend's (activity/correction); this package
// only keeps the list.
//
// The file holds times and app names and nothing else.
package correctionfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"

	"ohmytai/backend/activity/correction"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/strictjson"
)

// FileName is the file's name in a data directory.
const FileName = "corrections.json"

// Version of the file. A higher one is another program's to read and write.
const Version = 1

// MaxBytes holds correction.MaxCount of them with the longest names there are.
const MaxBytes = 4 << 20

var (
	ErrInvalid = errors.New("correctionfile: invalid")
	ErrNewer   = errors.New("correctionfile: from a newer version")
)

// What became of the file when it was read, as for the names.
const (
	StateOK = ""
	// StateReset: it could not be understood and was renamed, byte for byte.
	StateReset = "reset"
	// StateNewer: a later version wrote it. It stays, nothing is written and
	// no correction is applied: times show as recorded.
	StateNewer = "newer"
	// StateUnread: the system would not give it. As for StateNewer.
	StateUnread = "unread"
)

// Writable: a change may replace what is there.
func Writable(state string) bool { return state == StateOK || state == StateReset }

type file struct {
	Version     int                     `json:"version"`
	Corrections []correction.Correction `json:"corrections"`
}

// Encode is the file's content.
func Encode(l correction.List) ([]byte, error) {
	if !l.Valid() {
		return nil, ErrInvalid
	}
	b, err := json.Marshal(file{Version, append([]correction.Correction{}, l...)})
	if err != nil {
		return nil, err
	}
	if len(b)+1 > MaxBytes {
		return nil, correction.ErrFull
	}
	return append(b, '\n'), nil
}

// Parse reads the file's content.
func Parse(b []byte) (correction.List, error) {
	// The version first: a later one may have other fields.
	var head struct {
		Version int `json:"version"`
	}
	if len(b) > MaxBytes || json.Unmarshal(b, &head) != nil {
		return nil, ErrInvalid
	}
	if head.Version > Version {
		return nil, ErrNewer
	}
	var f file
	if strictjson.Decode(b, &f) != nil || f.Version != Version || !correction.List(f.Corrections).Valid() {
		return nil, ErrInvalid
	}
	return f.Corrections, nil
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

// Store reads and atomically replaces the file.
type Store struct {
	Path string
	Now  func() time.Time
	// Write replaces a file atomically; nil: settings.WriteAtomic. Tests make
	// it fail.
	Write func(path string, data []byte) error
}

// Load never fails: whatever is wrong with the file, the program works, shows
// the times as recorded and says by the state what happened.
func (s *Store) Load() (correction.List, string) {
	b, err := Read(s.Path)
	if err != nil {
		return nil, StateUnread
	}
	if b == nil {
		return nil, StateOK
	}
	l, err := Parse(b)
	switch {
	case err == nil:
		return l, StateOK
	case errors.Is(err, ErrNewer):
		return nil, StateNewer
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	if _, err := settings.KeepAside(s.Path, now()); err != nil {
		return nil, StateUnread
	}
	return nil, StateReset
}

// Save replaces the file with l. An empty list is written like any other, so
// that undoing the last correction lasts a power cut as every save does: taking
// the file away would not. Only where there is no file is none made for it.
func (s *Store) Save(l correction.List) error {
	b, err := Encode(l)
	if err != nil {
		return err
	}
	if old, err := Read(s.Path); err != nil {
		return err
	} else if bytes.Equal(old, b) || old == nil && len(l) == 0 {
		return nil
	}
	write := s.Write
	if write == nil {
		write = settings.WriteAtomic
	}
	return write(s.Path, b)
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
