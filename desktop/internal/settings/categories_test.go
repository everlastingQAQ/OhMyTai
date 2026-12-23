package settings

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"ohmytai/desktop/internal/strictjson"
)

const writing = "k0000000a"

// mine is valid() with a category of the user's own holding the editor.
func mine() Settings {
	s := valid()
	s.Categories = []Category{{"Work", "上班", "lake"}, {writing, "写作 ✍", "moss"}}
	s.Apps = []App{{Exe: "editor.exe", Name: "Editor", Category: writing}, {Exe: "chat.exe", Name: "Chat", Category: "Work"}}
	return s
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

func load(t *testing.T, st *Store) LoadResult {
	t.Helper()
	r, err := st.Load()
	if err != nil || r.Reset {
		t.Fatal(r, err)
	}
	return r
}

func TestOwnCategoriesLiveBesideTheOldFile(t *testing.T) {
	key := mine().Apps[0].Key()
	dir := t.TempDir()
	st := &Store{Path: filepath.Join(dir, "settings.json")}
	file := filepath.Join(dir, "categories.json")
	plain, err := st.Save(valid())
	if err != nil || !slices.Equal(plain.Categories, builtin) || read(t, file) != "" {
		t.Fatal("a file for the beginning", err)
	}
	s := mine()
	s.Rev = plain.Rev
	saved, err := st.Save(s)
	if err != nil || saved.Rev != 2 || saved.Apps[0].Category != writing || !slices.Equal(saved.Categories, s.Categories) {
		t.Fatal(saved, err)
	}
	r := load(t, st)
	if r.Settings.Rev != 2 || !slices.Equal(r.Settings.Apps, saved.Apps) || !slices.Equal(r.Settings.Categories, saved.Categories) {
		t.Fatal(r.Settings)
	}

	// The previous version decodes strictly and knows six words.
	var old struct {
		Mode      string   `json:"mode"`
		Version   int      `json:"version"`
		Rev       uint64   `json:"rev"`
		Consent   Consent  `json:"consent"`
		Paused    bool     `json:"paused"`
		Autostart bool     `json:"autostart"`
		Sites     Sites    `json:"sites"`
		Apps      []App    `json:"apps"`
		Domains   []Domain `json:"domains"`
	}
	if err := strictjson.Decode([]byte(read(t, st.Path)), &old); err != nil || old.Version != 2 || old.Apps[0].Category != "Other" || old.Apps[1].Category != "Work" {
		t.Fatal(old, err)
	}

	// A map entry is stale once the older version has moved the app, when
	// its category is gone, or when a removed built-in one is named.
	before, list := read(t, st.Path), read(t, file)
	for _, c := range []struct{ settings, categories, editor, chat string }{
		{strings.Replace(before, `"Other"`, `"Study"`, 1), list, Uncategorized, "Work"},
		{strings.Replace(before, `"Other"`, `"Work"`, 1), list, "Work", "Work"},
		{before, strings.Replace(list, `"`+key+`": "k0000000a"`, `"`+key+`": "k0000000b"`, 1), Uncategorized, "Work"},
		{strings.Replace(before, `"Work"`, `"Entertainment"`, 1), list, writing, Uncategorized},
		{before, "", "Other", "Work"},
	} {
		if err := os.WriteFile(st.Path, []byte(c.settings), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(c.categories), 0600); err != nil {
			t.Fatal(err)
		}
		if c.categories == "" {
			_ = os.Remove(file)
		}
		if a := load(t, st).Settings.Apps; a[0].Category != c.editor || a[1].Category != c.chat {
			t.Fatal(c, a)
		}
	}

	// All removed stays all removed, and the list outlives the settings.
	s = valid()
	s.Categories, s.Apps[0].Category = []Category{}, ""
	if saved, err = st.Save(s); err != nil || saved.Apps[0].Category != Uncategorized {
		t.Fatal(saved, err)
	}
	for _, damage := range []func() error{func() error { return nil }, func() error { return os.WriteFile(st.Path, []byte("{"), 0600) }, func() error { return os.Remove(st.Path) }} {
		_ = damage()
		r, err := st.Load()
		if err != nil || r.Settings.Categories == nil || len(r.Settings.Categories) != 0 || r.Settings.Known("Work") != Uncategorized {
			t.Fatal(r, err)
		}
	}
}

func TestDamagedCategoriesLeaveTheSettings(t *testing.T) {
	dir := t.TempDir()
	now := func() time.Time { return time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC) }
	st := &Store{Path: filepath.Join(dir, "settings.json"), Now: now}
	file := filepath.Join(dir, "categories.json")
	if _, err := st.Save(mine()); err != nil {
		t.Fatal(err)
	}
	original, kept := read(t, file), map[string]string{}
	entry := `"` + mine().Apps[0].Key() + `": "k0000000a"`
	for _, c := range [][2]string{
		{`"version": 1`, `"version": 2`}, {`"version": 1`, `"version": 1, "extra": 0`}, {`"colour": "moss"`, `"colour": "#123456"`},
		{`"name": "上班",`, ``}, {entry, strings.Replace(entry, `"k0000000a"`, `"Work"`, 1)},
		{entry, strings.Replace(entry, `"k0000000a"`, "null", 1)}, {entry, entry + ", " + entry},
		{`"apps": {`, `"apps": null, "x": {`}, {original, "]"},
	} {
		bad := strings.Replace(original, c[0], c[1], 1)
		if bad == original {
			t.Fatal("fixture", c)
		}
		if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		r := load(t, st)
		if !strings.HasPrefix(r.BadCategories, "categories.json.bad-20261201T080000Z") || !slices.Equal(r.Settings.Categories, builtin) ||
			r.Settings.Apps[0].Category != "Other" || !r.Settings.Consent.Granted || r.Settings.Paused || r.Invalidated {
			t.Fatal(c, r)
		}
		kept[r.BadCategories] = bad
	}
	for name, want := range kept {
		if read(t, filepath.Join(dir, name)) != want {
			t.Fatal("original not kept", name)
		}
	}
	if len(kept) != 9 {
		t.Fatal("backups collided", kept)
	}
	// Unreadable is an I/O error, and nothing is renamed, not even a bad
	// settings file.
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.Path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(); err == nil || read(t, st.Path) != "{" {
		t.Fatal("loaded past an unreadable file", err)
	}
}

func TestFailedWritesKeepThePreviousState(t *testing.T) {
	dir := t.TempDir()
	st := &Store{Path: filepath.Join(dir, "settings.json")}
	file, blocked := filepath.Join(dir, "categories.json"), filepath.Join(dir, "blocked")
	if err := os.MkdirAll(filepath.Join(blocked, "x"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, from := range []Settings{valid(), mine()} {
		from.Rev = 0
		if _, err := st.Save(from); err != nil {
			t.Fatal(err)
		}
		before, list := load(t, st), read(t, file)
		next := mine()
		next.Categories[1].Name = "改"
		for _, broken := range []*Store{
			{Path: blocked, Categories: file}, // settings.json cannot be replaced
			{Path: st.Path, Categories: filepath.Join(dir, "absent", "categories.json")},
		} {
			if _, err := broken.Save(next); err == nil {
				t.Fatal("saved")
			}
			after := load(t, st)
			if read(t, file) != list || after.Settings.Rev != before.Settings.Rev || !slices.Equal(after.Settings.Apps, before.Settings.Apps) ||
				!slices.Equal(after.Settings.Categories, before.Settings.Categories) {
				t.Fatal(after, before)
			}
		}
	}
}

func TestCategoryRules(t *testing.T) {
	one := func(id, name, colour string) Settings {
		s := Default()
		s.Categories = []Category{{id, name, colour}}
		return s
	}
	for _, s := range []Settings{
		one("Work", "a", "ab"), one(writing, strings.Repeat("写", 20), strings.Repeat("a", 16)),
		one(writing, "A b+1·é́ 👩‍💻", "lake"), one(writing, strings.Repeat("👩", 20), "lake"),
	} {
		if err := s.Validate(); err != nil {
			t.Error(s.Categories, err)
		}
	}
	many := Default()
	many.Categories = nil
	for i := range maxCategories + 1 {
		many.Categories = append(many.Categories, Category{"k000000" + strconv.FormatInt(int64(i+16), 16), strconv.Itoa(i), "grey"})
	}
	bad := []Settings{many,
		one("work", "a", "ab"), one("Uncategorized", "a", "ab"), one("k0000000", "a", "ab"), one("k0000000A", "a", "ab"), one("k000000000", "a", "ab"),
		one(writing, "a", "a"), one(writing, "a", "Lake"), one(writing, "a", strings.Repeat("a", 17)), one(writing, "a", "a-b"),
		one(writing, "", "ab"), one(writing, " a", "ab"), one(writing, "a ", "ab"), one(writing, "a\tb", "ab"), one(writing, "a\nb", "ab"),
		one(writing, "a\u3000b", "ab"), one(writing, "a\u200bb", "ab"), one(writing, "a\xff", "ab"),
		one(writing, strings.Repeat("写", 21), "ab"), one(writing, strings.Repeat("👩", 19)+strings.Repeat("\u200d", 7), "ab"),
		one(writing, "未分类", "ab"), one(writing, "全部", "ab"), one(writing, "不记录", "ab"),
	}
	for _, pair := range [][2]Category{
		{{writing, "a", "ab"}, {writing, "b", "ab"}}, {{writing, "Read", "ab"}, {"Work", "read", "ab"}},
	} {
		s := Default()
		s.Categories = pair[:]
		bad = append(bad, s)
	}
	gone := valid()
	gone.Categories = []Category{}
	bad = append(bad, gone)
	for _, s := range bad {
		if err := s.Validate(); !errors.Is(err, ErrInvalid) {
			t.Error(s.Categories, err)
		}
	}
	// Neither a copy nor what the page is told shares the list.
	s := Default()
	s.Clone().Categories[0].Name = "x"
	s.Public().Categories[1].Name = "x"
	if !slices.Equal(s.Categories, builtin) || !slices.Equal((Settings{}).Public().Categories, builtin) {
		t.Fatal(s.Categories)
	}
}
