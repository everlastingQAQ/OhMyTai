package settings

import (
	"slices"
	"strings"

	"ohmytai/desktop/internal/lang"
)

// What is kept of a category is its Chinese name, whatever language is in
// force. One of the five that still has the name it was shipped with is
// called by that name in the language of who reads it; a name the user gave
// stays as given.

// englishNames of the five, by ID.
var englishNames = map[string]string{
	"Work": "Work", "Study": "Study", "Communication": "Communication", "Entertainment": "Entertainment", other: "Other",
}

// englishReserved are the words an English page uses itself, as reservedNames
// are the Chinese ones. They bind only what is typed while English is in
// force: a category that has one of them already stays.
var englishReserved = []string{"Uncategorized", "All", "Not recorded"}

// shippedName is what the program calls the one of the five with that ID, ""
// for any other ID.
func shippedName(id string) string {
	if i := slices.IndexFunc(builtin, func(c Category) bool { return c.ID == id }); i >= 0 {
		return builtin[i].Name
	}
	return ""
}

// CategoryName is what c is called in l among all the user's categories.
// Where the English name of one of the five is taken by another, it keeps its
// Chinese one, so that no two are called the same.
func (s Settings) CategoryName(c Category, l lang.Lang) string {
	if l != lang.EN || c.Name != shippedName(c.ID) {
		return c.Name
	}
	english := englishNames[c.ID]
	if slices.ContainsFunc(s.categories(), func(o Category) bool { return o.ID != c.ID && strings.EqualFold(o.Name, english) }) {
		return c.Name
	}
	return english
}

// StoredName is what to keep for a name typed while l is in force, and
// whether it may be used at all. The English name of one of the five, given
// to that one, is its shipped name and no new one.
func (s Settings) StoredName(id, name string, l lang.Lang) (string, bool) {
	if l != lang.EN {
		return name, true
	}
	if english := englishNames[id]; english != "" && name == english {
		return shippedName(id), true
	}
	if slices.ContainsFunc(englishReserved, func(w string) bool { return strings.EqualFold(w, name) }) {
		return name, false
	}
	// No name of one of the five as it is shown.
	for _, c := range s.categories() {
		if c.ID != id && c.Name == shippedName(c.ID) && strings.EqualFold(englishNames[c.ID], name) {
			return name, false
		}
	}
	return name, true
}
