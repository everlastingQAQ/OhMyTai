package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ohmytai/desktop/internal/strictjson"
)

// Category is one of the user's: the five every installation begins with, or one of their own.
type Category struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Colour string `json:"colour"`
}

const (
	other         = "Other"
	maxCategories = 64
)

// The IDs are the words settings.json has always held.
var builtin = []Category{
	{"Work", "工作", "lake"},
	{"Study", "学习", "amber"},
	{"Communication", "沟通", "violet"},
	{"Entertainment", "娱乐", "coral"},
	{other, "其他", "grey"},
}

var (
	ownID      = regexp.MustCompile(`^k[0-9a-f]{8}$`)
	colourWord = regexp.MustCompile(`^[a-z]{2,16}$`) // the page knows which exist
)

// The page uses these words itself.
var reservedNames = []string{"未分类", "全部", "不记录"}

func isBuiltin(id string) bool {
	return slices.ContainsFunc(builtin, func(c Category) bool { return c.ID == id })
}

// StoredCategory is the ID of the category a record was stored with: records
// spell the five every installation begins with in small letters.
func StoredCategory(word string) string {
	for _, c := range builtin {
		if strings.EqualFold(c.ID, word) {
			return c.ID
		}
	}
	return Uncategorized
}

// ValidCategoryID: one of the five every installation begins with, or an ID
// the page makes for one of the user's own.
func ValidCategoryID(id string) bool { return isBuiltin(id) || ownID.MatchString(id) }

func (s Settings) categories() []Category {
	if s.Categories == nil {
		return builtin
	}
	return s.Categories
}

func (s Settings) has(id string) bool {
	return slices.ContainsFunc(s.categories(), func(c Category) bool { return c.ID == id })
}

// Known is id if the user still has that category. A suggestion for a newly
// found app, or a stored word, may name one they have removed.
func (s Settings) Known(id string) string {
	if s.has(id) {
		return id
	}
	return Uncategorized
}

// AsShipped: the user still has this one of the five under its own name, so it
// still means what it says.
func (s Settings) AsShipped(id string) bool {
	i := slices.IndexFunc(builtin, func(c Category) bool { return c.ID == id })
	return i >= 0 && slices.ContainsFunc(s.categories(), func(c Category) bool { return c.ID == id && c.Name == builtin[i].Name })
}

func validCategories(list []Category) bool {
	if len(list) > maxCategories {
		return false
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, c := range list {
		name := strings.ToLower(c.Name)
		if !isBuiltin(c.ID) && !ownID.MatchString(c.ID) || !colourWord.MatchString(c.Colour) ||
			!validCategoryName(c.Name) || ids[c.ID] || names[name] {
			return false
		}
		ids[c.ID], names[name] = true, true
	}
	return true
}

func validCategoryName(name string) bool {
	n := utf8.RuneCountInString(name)
	if !utf8.ValidString(name) || n < 1 || n > 20 || len(name) > 96 || name != strings.TrimSpace(name) || slices.Contains(reservedNames, name) {
		return false
	}
	for _, r := range name {
		// U+200D joins the parts of one emoji.
		if !unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S) && r != ' ' && r != '\u200d' {
			return false
		}
	}
	return true
}

// categories.json holds what the previous version of the program would
// reject in settings.json: the list, and which apps are in the user's own
// categories.
type categoryFile struct {
	Version int               `json:"version"`
	List    []Category        `json:"list"`
	Apps    map[string]string `json:"apps"`
}

const categoryVersion = 1

func (st *Store) categoryPath() string {
	if st.Categories != "" {
		return st.Categories
	}
	return filepath.Join(filepath.Dir(st.Path), "categories.json")
}

// readCategories returns what the file says, or the beginning when it is
// absent. A damaged file is kept aside and its new name returned.
func (st *Store) readCategories() (categoryFile, string, error) {
	start := categoryFile{Version: categoryVersion, List: builtin}
	path := st.categoryPath()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return start, "", nil
	}
	if err != nil {
		return categoryFile{}, "", err
	}
	var f categoryFile
	if strictjson.Decode(b, &f) == nil && f.valid() {
		return f, "", nil
	}
	bad, err := st.keepBad(path)
	return start, bad, err
}

func (f categoryFile) valid() bool {
	for key, id := range f.Apps {
		if key == "" || !ownID.MatchString(id) {
			return false
		}
	}
	return f.Version == categoryVersion && validCategories(f.List)
}

// apply puts the list and the apps of the user's own categories into s. A
// map entry counts only where settings.json still says Other: an older
// version, or a stop between the two writes, may have left it behind.
func (f categoryFile) apply(s *Settings) {
	s.Categories = slices.Clone(f.List)
	for i := range s.Apps {
		a := &s.Apps[i]
		if id, ok := f.Apps[a.Key()]; ok && a.Category == other {
			a.Category = id
		}
		if a.Category != Uncategorized {
			a.Category = s.Known(a.Category)
		}
	}
}

// split is s as the two files hold it. s must be valid.
func split(s Settings) (disk, categoryFile) {
	f := categoryFile{Version: categoryVersion, List: s.Categories, Apps: map[string]string{}}
	d := disk{s.Mode, s.Version, s.Rev, s.Consent, s.Paused, s.Autostart, s.Sites, slices.Clone(s.Apps), s.Domains}
	for i, a := range d.Apps {
		if ownID.MatchString(a.Category) {
			f.Apps[a.Key()] = a.Category
			d.Apps[i].Category = other
		}
	}
	return d, f
}

// writeCategories replaces categories.json if its content changes, and
// returns how to put the old state back. There is no file while everything is
// as it is at the beginning.
func (st *Store) writeCategories(f categoryFile) (undo func(), err error) {
	undo = func() {}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return undo, err
	}
	b = append(b, '\n')
	path := st.categoryPath()
	old, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if len(f.Apps) == 0 && slices.Equal(f.List, builtin) {
			return undo, nil
		}
		return func() { _ = os.Remove(path) }, WriteAtomic(path, b)
	case err != nil:
		return undo, err
	case bytes.Equal(old, b):
		return undo, nil
	}
	return func() { _ = WriteAtomic(path, old) }, WriteAtomic(path, b)
}
