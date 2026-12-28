package appnames

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

func join(t *testing.T, d Doc, head string, names []string, category string) Doc {
	t.Helper()
	out, err := d.Join(head, names, category)
	if err != nil {
		t.Fatal(head, names, err)
	}
	return out
}

func bytesOf(t *testing.T, d Doc) []byte {
	t.Helper()
	b, err := d.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMergesStayFlat(t *testing.T) {
	d := join(t, New(), "a", []string{"b", "c"}, "Work")
	d = join(t, d, "x", []string{"y"}, "Study")
	// The head of one merge brings its names along.
	d = join(t, d, "x", []string{"a"}, "Study")
	if len(d.Merges) != 1 || d.Merges[0].Head != "x" || !slices.Equal(d.Merges[0].Names, []string{"a", "b", "c", "y"}) {
		t.Fatal(d.Merges)
	}
	index := d.Index()
	for _, key := range []string{"a", "b", "c", "y", "x"} {
		if index.Head(key) != "x" {
			t.Fatal(key, index.Head(key))
		}
	}
	// Only whole apps are merged: a part is not taken out of one on its own.
	// No chains, no cycles: a part is no head, and nothing is part of itself.
	for _, bad := range []struct {
		head  string
		names []string
	}{{"z", []string{"b"}}, {"y", []string{"w"}}, {"x", []string{"x"}}, {"x", nil}, {"w", []string{"w"}}, {"w", []string{"a b/c"}}} {
		if _, err := d.Join(bad.head, bad.names, ""); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestSplitAndUndoRestoreTheFile(t *testing.T) {
	before := New().Categorize([]string{"old one", "b"}, "Study")
	before = join(t, before, "g", []string{"h"}, "Work")
	want := bytesOf(t, before)

	merged := join(t, before, "old one", []string{"b", "c"}, "Entertainment")
	// The merge's category is its own; the names keep theirs underneath.
	merged = merged.Categorize([]string{"old one"}, "Communication")
	if merged.Index().Category("old one") != "Communication" || merged.Names["old one"] != "Study" || merged.Names["b"] != "Study" {
		t.Fatal(merged)
	}
	apart, err := merged.Split("old one")
	if err != nil || !bytes.Equal(bytesOf(t, apart), want) {
		t.Fatal(string(bytesOf(t, apart)), err)
	}
	if _, err := apart.Split("old one"); err == nil {
		t.Fatal("split what is not merged")
	}
	if !bytes.Equal(bytesOf(t, before), want) {
		t.Fatal("an operation changed its source")
	}
}

// A merge of merged apps gives them back as they were, category and all.
func TestSplitGivesBackEarlierMerges(t *testing.T) {
	first := join(t, New().Categorize([]string{"e"}, "Study"), "a", []string{"b"}, "Other")
	first = first.Categorize([]string{"a"}, "Work")
	want := bytesOf(t, first)
	for label, c := range map[string]struct {
		head  string
		names []string
	}{
		"into another app":            {"c", []string{"a"}},
		"its part becomes the head":   {"b", []string{"a"}},
		"its part leads, with others": {"b", []string{"a", "c"}},
	} {
		merged := join(t, first, c.head, c.names, "Entertainment")
		if len(merged.Merges) != 1 || merged.Merges[0].Head != c.head || len(merged.Merges[0].Was) != 1 {
			t.Fatal(label, merged.Merges)
		}
		apart, err := merged.Split(c.head)
		if err != nil || !bytes.Equal(bytesOf(t, apart), want) {
			t.Fatal(label, string(bytesOf(t, apart)), err)
		}
	}

	// Names added one at a time to one app all come apart; what it took in does not.
	d := join(t, first, "c", []string{"a"}, "Study")
	d = join(t, d, "c", []string{"d"}, "Study")
	d = join(t, d, "c", []string{"e"}, "Study")
	apart, err := d.Split("c")
	if err != nil || !bytes.Equal(bytesOf(t, apart), want) {
		t.Fatal(string(bytesOf(t, apart)), err)
	}
	// And an app that took one in is given back with what it remembers.
	x := join(t, first, "c", []string{"a"}, "Study")
	y := join(t, x, "f", []string{"c"}, "Other")
	back, err := y.Split("f")
	if err != nil || !bytes.Equal(bytesOf(t, back), bytesOf(t, x)) {
		t.Fatal(string(bytesOf(t, back)), err)
	}
	if back, err = back.Split("c"); err != nil || !bytes.Equal(bytesOf(t, back), want) {
		t.Fatal(string(bytesOf(t, back)), err)
	}
	read, err := Parse(bytesOf(t, y))
	if err != nil || !bytes.Equal(bytesOf(t, read), bytesOf(t, y)) {
		t.Fatal(err)
	}
}

// What is kept to be given back is bounded and has to add up.
func TestWhatMergesKeepIsChecked(t *testing.T) {
	// The depth is bounded, and no more than fits is read either.
	deep := join(t, New(), "n0", []string{"leaf"}, "")
	for i := 1; i < MaxDepth; i++ {
		deep = join(t, deep, fmt.Sprint("n", i), []string{fmt.Sprint("n", i-1)}, "")
	}
	if _, err := deep.Join("over", []string{fmt.Sprint("n", MaxDepth-1)}, ""); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	for _, bad := range []string{
		// What is given back must be of the app's own names, other apps than
		// itself, and apart from one another.
		`{"version":1,"names":{},"merges":[{"head":"a","names":["b"],"was":[{"head":"c","names":["b"]}]}]}`,
		`{"version":1,"names":{},"merges":[{"head":"a","names":["b","c"],"was":[{"head":"a","names":["b"]}]}]}`,
		`{"version":1,"names":{},"merges":[{"head":"a","names":["b","c","d"],"was":[{"head":"b","names":["c"]},{"head":"d","names":["c"]}]}]}`,
		`{"version":1,"names":{},"merges":[{"head":"a","names":["b","c"],"was":[{"head":"b","names":["c"],"was":[{"head":"a","names":["c"]}]}]}]}`,
		`{"version":1,"names":{},"merges":[{"head":"a","names":["b"],"was":[{"head":"b","names":[]}]}]}`,
	} {
		if _, err := Parse([]byte(bad)); !errors.Is(err, ErrInvalid) {
			t.Error(bad, err)
		}
	}
}

func TestParse(t *testing.T) {
	good := join(t, New().Categorize([]string{"微信", "OMT-p0123456789abcdef0123456789abcdef"}, "k0123abcd"), "a b", []string{"c_d+e-f.exe"}, "Uncategorized")
	got, err := Parse(bytesOf(t, good))
	if err != nil || !reflect.DeepEqual(got, good) {
		t.Fatal(got, err)
	}
	if _, err := Parse([]byte(`{"version":2,"anything":true}`)); !errors.Is(err, ErrNewer) {
		t.Fatal(err)
	}
	for _, bad := range []string{
		``, `{}`, `null`, `{"version":1}`, `{"version":0,"names":{},"merges":[]}`,
		`{"version":1,"names":{},"merges":[],"extra":1}`,
		`{"version":1,"names":{"a":"nothing"},"merges":[]}`,
		`{"version":1,"names":{"a/b":"Work"},"merges":[]}`,
		`{"version":1,"names":{},"merges":[{"head":"a","names":[]}]}`,
		`{"version":1,"names":{},"merges":[{"head":"a","names":["a"]}]}`,
		`{"version":1,"names":{},"merges":[{"head":"a","names":["b"]},{"head":"b","names":["c"]}]}`,
		`{"version":1,"names":{},"merges":[{"head":"a","names":["b"]},{"head":"c","names":["b"]}]}`,
	} {
		if _, err := Parse([]byte(bad)); !errors.Is(err, ErrInvalid) {
			t.Error(bad, err)
		}
	}
}

func TestStoreKeepsWhatItCannotRead(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Path: filepath.Join(dir, "names.json"), Now: func() time.Time { return time.Unix(0, 0) }}
	if d, state := s.Load(); !d.Empty() || state != StateOK {
		t.Fatal(d, state)
	}
	full := New().Categorize([]string{"a"}, "Work")
	undo, err := s.Save(full)
	if err != nil {
		t.Fatal(err)
	}
	if d, state := s.Load(); state != StateOK || !reflect.DeepEqual(d, full) {
		t.Fatal(d, state)
	}
	undo()
	if _, err := os.Stat(s.Path); !os.IsNotExist(err) {
		t.Fatal("undo left a file")
	}
	if _, err := s.Save(full); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(New()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Path); !os.IsNotExist(err) {
		t.Fatal("nothing to say, yet a file")
	}

	damaged := []byte(`{"version":1,`)
	if err := os.WriteFile(s.Path, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	if d, state := s.Load(); !d.Empty() || state != StateReset {
		t.Fatal(d, state)
	}
	if kept, err := os.ReadFile(s.Path + ".bad-19700101T000000Z"); err != nil || !bytes.Equal(kept, damaged) {
		t.Fatal(string(kept), err)
	}

	newer := []byte(`{"version":9}`)
	if err := os.WriteFile(s.Path, newer, 0o600); err != nil {
		t.Fatal(err)
	}
	if d, state := s.Load(); !d.Empty() || state != StateNewer || Writable(state) {
		t.Fatal(d, state)
	}
	if kept, _ := os.ReadFile(s.Path); !bytes.Equal(kept, newer) {
		t.Fatal("a newer file was touched")
	}
}
