package suggestfile_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "ohmytai/desktop/internal/suggestfile"
)

func TestDocSortsAndKeepsOnce(t *testing.T) {
	d, err := s.New().Decline("b", "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	d, err = d.Keep("微信")
	if err != nil || !slices.Equal(d.Declined, []string{"a", "b"}) || !d.IsDeclined("a") || d.IsDeclined("微信") || !d.IsKept("微信") {
		t.Fatalf("%+v %v", d, err)
	}
	// A change leaves what it was made from alone.
	more, _ := d.Decline("0")
	if d.IsDeclined("0") || !more.IsDeclined("a") || d.Equal(more) {
		t.Fatal("shared")
	}
	many := make([]string, s.MaxKeys+1)
	for i := range many {
		many[i] = "n" + strings.Repeat("x", i%50) + string(rune('一'+i))
	}
	if _, err := s.New().Decline(many...); !errors.Is(err, s.ErrFull) {
		t.Fatalf("full: %v", err)
	}
}

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), s.FileName)
	st := &s.Store{Path: path, Now: func() time.Time { return time.Unix(0, 0) }}
	if d, state := st.Load(); !d.Empty() || state != s.StateOK {
		t.Fatal(state)
	}
	d, _ := s.New().Decline("OMT-x0123")
	if err := st.Save(d); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != `{"version":1,"declined":["OMT-x0123"],"kept":[]}`+"\n" {
		t.Fatalf("%q", b)
	}
	if got, state := st.Load(); !got.Equal(d) || state != s.StateOK {
		t.Fatal(got, state)
	}
	if err := st.Save(s.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an empty list has no file")
	}
}

func TestStoreKeepsWhatItCannotRead(t *testing.T) {
	for content, want := range map[string]string{
		`{"version":2,"other":1}`:                            s.StateNewer,
		`{"version":1,`:                                      s.StateReset,
		`{"version":1,"declined":["b","a"],"kept":[]}`:       s.StateReset,
		`{"version":1,"declined":[],"kept":[],"more":true}`:  s.StateReset,
		`{"version":1,"declined":null,"kept":[]}`:            s.StateReset,
		`{"version":1,"declined":["a","a"],"kept":[]}`:       s.StateReset,
		`{"version":1,"declined":[""],"kept":[]}`:            s.StateReset,
		`{"version":0,"declined":[],"kept":[]}`:              s.StateReset,
		`{"version":1,"declined":[],"kept":[],"kept":["a"]}`: s.StateReset,
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, s.FileName)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		d, state := (&s.Store{Path: path}).Load()
		if state != want || !d.Empty() {
			t.Errorf("%s: %q", content, state)
		}
		// Byte for byte, where it was or beside.
		files, _ := filepath.Glob(filepath.Join(dir, "*"))
		if len(files) != 1 {
			t.Errorf("%s: %v", content, files)
			continue
		}
		if b, _ := os.ReadFile(files[0]); string(b) != content {
			t.Errorf("%s: kept as %q", content, b)
		}
		if s.Writable(state) != (state == s.StateReset) {
			t.Errorf("%s: writable", state)
		}
	}
}
