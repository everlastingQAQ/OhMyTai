package appid

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"ohmytai/desktop/internal/lang"
)

// Hint is temporary display text supplied by the application. It never
// participates in matching or in a persisted settings entry.
type Choice struct {
	Hint     string `json:"hint,omitempty"`
	ID       string `json:"id"`
	Exe      string `json:"exe"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

// Artwork is optional, local presentation data only. It carries no process,
// shortcut, package, or directory identifiers and is never written to disk.
type Artwork struct {
	Hint  string `json:"hint,omitempty"`
	Label string `json:"label,omitempty"`
	PNG   string `json:"png,omitempty"`
}
type Reader func(Identity, Locator) Artwork

func displayLabel(s string) string {
	if s == "" || len(s) > 256 || !utf8.ValidString(s) || strings.ContainsAny(s, `/\:?#@`) || strings.ContainsRune(s, utf8.RuneError) || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return ""
	}
	return Label(s)
}

func productHint(product, company string) string {
	label, maker := displayLabel(product), displayLabel(company)
	switch {
	case label == "":
		return maker
	case maker == "" || strings.EqualFold(label, maker):
		return label
	default:
		return label + " · " + maker
	}
}

func SuggestChoice(id Identity, label string, l lang.Lang) *Choice {
	if !id.Valid() || SharedHost(id.Exe) && id.ID[0] != 'p' {
		return nil
	}
	name, cat := Suggest(id.Exe, l)
	if safe := displayLabel(label); safe != "" {
		name = safe
		// A label with nothing to show in it reads as no name.
		if safe == unnamedApp.In(lang.ZH) {
			name = unnamedApp.In(l)
		}
	}
	if id.Exe == "" && name == unnamedApp.In(l) {
		name = storeApp.In(l) + " " + id.ID[1:7]
	}
	return &Choice{ID: id.ID, Exe: id.Exe, Name: name, Category: cat}
}
