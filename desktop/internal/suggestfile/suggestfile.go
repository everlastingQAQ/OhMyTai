// Package suggestfile owns suggestions.json: the apps that are not to be
// offered a suggested category again, by key. Nothing else is in it: which
// apps may be offered one, and which, is decided elsewhere.
package suggestfile

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"time"

	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/strictjson"
)

// FileName is the file's name in a data directory.
const FileName = "suggestions.json"

// Version of the file. A higher one is another program's to read and write.
const Version = 1

// Bounds, far above what one person's apps come to.
const (
	MaxKeys  = 4096 // of either list
	MaxBytes = 2 << 20
)

var (
	ErrInvalid = errors.New("suggestfile: invalid")
	ErrNewer   = errors.New("suggestfile: from a newer version")
	ErrFull    = errors.New("suggestfile: too many names")
)

// What became of the file when it was read, as for the names.
const (
	StateOK = ""
	// StateReset: it could not be understood and was renamed, byte for byte.
	StateReset = "reset"
	// StateNewer: a later version wrote it. It stays and nothing is written.
	StateNewer = "newer"
	// StateUnread: the system would not give it. As for StateNewer.
	StateUnread = "unread"
)

// Writable: what was said before is known, and a change may replace it.
func Writable(state string) bool { return state == StateOK || state == StateReset }

// Doc is what the file says. Both lists are sorted, each key once.
type Doc struct {
	Version int `json:"version"`
	// Declined: the user turned the suggestion down. They can be shown, and
	// still be chosen.
	Declined []string `json:"declined"`
	// Kept: the user put the app into no category by hand. That is a choice,
	// and it gets no suggestion.
	Kept []string `json:"kept"`
}

// New says nothing.
func New() Doc { return Doc{Version: Version, Declined: []string{}, Kept: []string{}} }

// Empty: there is nothing a file would have to say.
func (d Doc) Empty() bool { return len(d.Declined) == 0 && len(d.Kept) == 0 }

func (d Doc) IsDeclined(key string) bool { _, ok := slices.BinarySearch(d.Declined, key); return ok }
func (d Doc) IsKept(key string) bool     { _, ok := slices.BinarySearch(d.Kept, key); return ok }

// Decline is d with these keys turned down.
func (d Doc) Decline(keys ...string) (Doc, error) {
	out := d.clone()
	out.Declined = add(out.Declined, keys)
	return out, out.check()
}

// Undecline takes turning these down back.
func (d Doc) Undecline(keys ...string) Doc {
	out := d.clone()
	out.Declined = slices.DeleteFunc(out.Declined, func(k string) bool { return slices.Contains(keys, k) })
	return out
}

// Keep is d with these keys kept in no category.
func (d Doc) Keep(keys ...string) (Doc, error) {
	out := d.clone()
	out.Kept = add(out.Kept, keys)
	return out, out.check()
}

// Equal: both say the same.
func (d Doc) Equal(o Doc) bool {
	return slices.Equal(d.Declined, o.Declined) && slices.Equal(d.Kept, o.Kept)
}

func (d Doc) clone() Doc {
	c := New()
	c.Declined, c.Kept = append(c.Declined, d.Declined...), append(c.Kept, d.Kept...)
	return c
}

func add(list, keys []string) []string {
	list = append(list, keys...)
	slices.Sort(list)
	return slices.Compact(list)
}

func (d Doc) check() error {
	if len(d.Declined) > MaxKeys || len(d.Kept) > MaxKeys {
		return ErrFull
	}
	for _, list := range [][]string{d.Declined, d.Kept} {
		for i, key := range list {
			if !settings.ValidName(key) || i > 0 && list[i-1] >= key {
				return ErrInvalid
			}
		}
	}
	return nil
}

// Encode is the file's content.
func (d Doc) Encode() ([]byte, error) {
	if err := d.clone().check(); err != nil {
		return nil, err
	}
	b, err := json.Marshal(d.clone())
	if err != nil {
		return nil, err
	}
	if len(b)+1 > MaxBytes {
		return nil, ErrFull
	}
	return append(b, '\n'), nil
}

// Parse reads the file's content.
func Parse(b []byte) (Doc, error) {
	// The version first: a later one may have other fields.
	var head struct {
		Version int `json:"version"`
	}
	if len(b) > MaxBytes || json.Unmarshal(b, &head) != nil {
		return New(), ErrInvalid
	}
	if head.Version > Version {
		return New(), ErrNewer
	}
	var d Doc
	if strictjson.Decode(b, &d) != nil || d.Version != Version || d.Declined == nil || d.Kept == nil || d.check() != nil {
		return New(), ErrInvalid
	}
	return d, nil
}

// Store reads and atomically replaces the file.
type Store struct {
	Path string
	Now  func() time.Time
	// Write replaces a file atomically; nil: settings.WriteAtomic. Tests make
	// it fail.
	Write func(path string, data []byte) error
}

func (s *Store) read() ([]byte, error) {
	f, err := os.Open(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, MaxBytes+1))
}

// Load never fails: whatever is wrong with the file, the program works, and
// says by the state what happened.
func (s *Store) Load() (Doc, string) {
	b, err := s.read()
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

// Save replaces the file with d; one that says nothing has no file.
func (s *Store) Save(d Doc) error {
	if d.Empty() {
		if err := os.Remove(s.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := d.Encode()
	if err != nil {
		return err
	}
	write := s.Write
	if write == nil {
		write = settings.WriteAtomic
	}
	return write(s.Path, b)
}
