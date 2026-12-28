package correctionfile_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity/correction"
	f "ohmytai/desktop/internal/correctionfile"
)

var list = correction.List{{ID: 1, Start: 100, End: 200, Made: 300}, {ID: 7, Start: 150, End: 400, App: "微信", Category: "communication", Made: 500}}

func store(t *testing.T, content string) *f.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), f.FileName)
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &f.Store{Path: path, Now: func() time.Time { return time.Date(2026, 12, 25, 1, 2, 3, 0, time.UTC) }}
}

func content(t *testing.T, s *f.Store) string {
	t.Helper()
	b, err := os.ReadFile(s.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

func TestSaveAndLoad(t *testing.T) {
	s := store(t, "")
	if l, state := s.Load(); l != nil || state != f.StateOK {
		t.Fatal(l, state)
	}
	if err := s.Save(list); err != nil {
		t.Fatal(err)
	}
	if l, state := s.Load(); !slices.Equal(l, list) || state != f.StateOK {
		t.Fatal(l, state)
	}
	// Nothing but times, the app and its category.
	if got := content(t, s); got != `{"version":1,"corrections":[{"id":1,"start":100,"end":200,"made":300},`+
		`{"id":7,"start":150,"end":400,"app":"微信","category":"communication","made":500}]}`+"\n" {
		t.Fatal(got)
	}
	s.Write = func(string, []byte) error { return errors.New("full disk") }
	before := content(t, s)
	if err := s.Save(list[:1]); err == nil || content(t, s) != before {
		t.Fatal("a failed write changed the file", err)
	}
	// Taking the last one back is a write, not a removal: it lasts as they do.
	s.Write = nil
	if err := s.Save(nil); err != nil {
		t.Fatal(err)
	}
	if got := content(t, s); got != `{"version":1,"corrections":[]}`+"\n" {
		t.Fatalf("%q", got)
	}
	if l, state := s.Load(); len(l) != 0 || state != f.StateOK {
		t.Fatal(l, state)
	}
	if err := f.SetAside(s.Path, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	if aside, _ := filepath.Glob(s.Path + "*"); len(aside) != 1 {
		t.Fatal("set aside", aside)
	}
	// Where there is no file, none is made to say that there is nothing.
	if err := os.Remove(s.Path); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(nil); err != nil || content(t, s) != "" {
		t.Fatal(err)
	}
}

func TestDamagedAndNewerFiles(t *testing.T) {
	for _, bad := range []string{"{", `{"version":1}`, `{"version":1,"corrections":null}`,
		`{"version":1,"corrections":[{"id":1,"start":5,"end":5,"made":1}]}`,
		`{"version":1,"corrections":[{"id":2,"start":1,"end":5,"made":1},{"id":1,"start":1,"end":5,"made":1}]}`,
		`{"version":1,"corrections":[],"other":1}`, `{"version":0,"corrections":[]}`, strings.Repeat(" ", f.MaxBytes+1)} {
		s := store(t, bad)
		if l, state := s.Load(); l != nil || state != f.StateReset {
			t.Fatal(state)
		}
		if b, err := os.ReadFile(s.Path + ".bad-20261225T010203Z"); err != nil || string(b) != bad {
			t.Fatal("not kept byte for byte", err)
		}
	}
	newer := `{"version":2,"corrections":[{"shape":"else"}]}`
	s := store(t, newer)
	if l, state := s.Load(); l != nil || state != f.StateNewer || f.Writable(state) || content(t, s) != newer {
		t.Fatal(state)
	}
	// A directory in the file's place: it cannot be read, and stays.
	s = store(t, "")
	if err := os.Mkdir(s.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, state := s.Load(); state != f.StateUnread || f.Writable(state) {
		t.Fatal(state)
	}
}

// As many corrections as are allowed, with the longest names there are, fit.
func TestTheBoundFits(t *testing.T) {
	var l correction.List
	name := strings.Repeat("长", 32) + ".exe"
	for i := range correction.MaxCount {
		l = append(l, correction.Correction{ID: int64(i) + 1<<52, Start: 1<<52 + int64(i), End: 1<<52 + int64(i) + 1,
			App: name, Category: "entertainment", Made: 1 << 52})
	}
	b, err := f.Encode(l)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.Parse(b); err != nil || len(got) != correction.MaxCount {
		t.Fatal(len(got), err)
	}
	t.Log(len(b), "bytes")
	if _, _, err := l.Add(correction.Correction{Start: 1, End: 2, Made: 2}); !errors.Is(err, correction.ErrFull) {
		t.Fatal(err)
	}
}
