package settings

import (
	"testing"

	"ohmytai/desktop/internal/lang"
)

// One of the five under its shipped name is called by it in either language;
// one the user renamed is not translated.
func TestCategoryName(t *testing.T) {
	s := Settings{Categories: []Category{{"Work", "工作", "lake"}, {"Study", "读书", "amber"}, {"k00000001", "画画", "grey"}}}
	for i, want := range []string{"Work", "读书", "画画"} {
		c := s.Categories[i]
		if got := s.CategoryName(c, lang.EN); got != want {
			t.Errorf("%s: %q", c.ID, got)
		}
		if got := s.CategoryName(c, lang.ZH); got != c.Name {
			t.Errorf("%s: %q", c.ID, got)
		}
	}
	// The beginning, where no list has been kept.
	if got := (Settings{}).CategoryName(builtin[2], lang.EN); got != "Communication" {
		t.Error(got)
	}
	// A category of the user's own already has the English name: no two alike.
	s.Categories = append(s.Categories, Category{"k00000002", "work", "lake"})
	if got := s.CategoryName(s.Categories[0], lang.EN); got != "工作" {
		t.Error(got)
	}
}

// What an English page shows of one of the five is not a new name for it, so
// the category does not count as renamed.
func TestStoredName(t *testing.T) {
	s := Settings{Categories: []Category{{"Work", "工作", "lake"}, {"Study", "读书", "amber"}}}
	for _, x := range []struct {
		id, name, stored string
		in               lang.Lang
		ok               bool
	}{
		{"Work", "Work", "工作", lang.EN, true},
		{"Study", "Study", "学习", lang.EN, true},
		{"Work", "Office", "Office", lang.EN, true},
		{"Work", "Work", "Work", lang.ZH, true}, // a Chinese user means it
		{"k00000001", "Work", "Work", lang.EN, false},
		{"k00000001", "WORK", "WORK", lang.EN, false},
		{"k00000001", "Study", "Study", lang.EN, true}, // 读书 is not called that
		{"k00000001", "All", "All", lang.EN, false},
		{"k00000001", "not recorded", "not recorded", lang.EN, false},
		{"k00000001", "All", "All", lang.ZH, true},
	} {
		if got, ok := s.StoredName(x.id, x.name, x.in); got != x.stored || ok != x.ok {
			t.Errorf("%s %q in %v: %q %t", x.id, x.name, x.in, got, ok)
		}
	}
	// Stored names are what AsShipped goes by.
	name, _ := s.StoredName("Work", "Work", lang.EN)
	s.Categories[0].Name = name
	if !s.AsShipped("Work") {
		t.Error("Work counts as renamed")
	}
}
