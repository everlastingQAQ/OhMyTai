package settings

import (
	"slices"
	"strconv"
	"strings"

	"ohmytai/desktop/internal/appid"
)

// Restore is from, as far as putting it in current's place is allowed: the
// apps and categories are from's, but consent, pause, autostart and the
// revision stay, and nothing that is not recorded now starts being recorded
// because of it.
func Restore(current, from Settings) (Settings, error) {
	out := from.Clone()
	out.Version, out.Rev = current.Version, current.Rev
	out.Consent, out.Paused, out.Autostart, out.Sites = current.Consent, current.Paused, current.Autostart, current.Sites
	if current.Mode == Selected {
		// Only the apps chosen now stay chosen.
		chosen := map[string]bool{}
		for _, a := range current.Apps {
			if current.Allowed(a) {
				chosen[a.Key()] = true
			}
		}
		out.Mode = Selected
		for i := range out.Apps {
			a := &out.Apps[i]
			switch {
			case !out.Allowed(*a) || chosen[a.Key()]:
			case a.ID != "":
				a.Source = "catalog" // known, and not chosen
			default:
				a.Policy = "Exclude"
			}
		}
	}
	// What is excluded now stays excluded, whatever the file says. So does what
	// is known and not chosen, where a chosen rule for its name would record it
	// if it had no row of its own.
	for _, a := range current.Apps {
		if a.Policy == "Exclude" || current.Mode == Selected && !current.Allowed(a) && out.coveredByName(a) {
			out.keep(a)
		}
	}
	return out, out.Validate()
}

// coveredByName reports whether a chosen name-wide rule could take in the
// precise program a. A packaged one keeps its identity while its executable
// changes, so any such rule could.
func (s Settings) coveredByName(a App) bool {
	if a.ID == "" {
		return false
	}
	packaged, byName := a.ID[0] == 'p', appid.Classic(a.Exe, "", "").ID
	return slices.ContainsFunc(s.Apps, func(b App) bool {
		key := b.Key()
		return key != a.ID && key[0] == 'x' && s.Allowed(b) && (packaged || key == byName)
	})
}

// keep puts a, a row that records nothing, into s. Only a row of the very same
// identity stands for it: a name or a record key, which a file may hold as it
// likes, says nothing about which program a row means.
func (s *Settings) keep(a App) {
	if i := slices.IndexFunc(s.Apps, func(b App) bool { return b.Key() == a.Key() }); i >= 0 {
		// A row not chosen was already made one that is not.
		if a.Policy != "Exclude" {
			return
		}
		s.Apps[i].Policy = "Exclude"
		// The exclusion covers other builds of its own executable.
		if a.Exe != "" {
			s.Apps[i].Exe = a.Exe
		}
		return
	}
	if a.Category != Uncategorized {
		a.Category = s.Known(a.Category)
	}
	names, records := map[string]bool{}, map[string]bool{}
	for _, b := range s.Apps {
		names[strings.ToLower(b.Name)], records[strings.ToLower(b.StorageKey())] = true, true
	}
	if a.ID == "" {
		// A legacy row records under its name or an older one: take a name
		// that is free as both.
		if records[strings.ToLower(a.StorageKey())] {
			a.Record = ""
		}
		a.Name = unused(a.Name, func(n string) bool {
			return names[n] || a.Record == "" && records[n]
		})
	} else {
		a.Name = unused(a.Name, func(n string) bool { return names[n] })
		// Its record key follows from the identity. Only a legacy row can
		// claim the same, and it moves.
		for i := range s.Apps {
			if b := &s.Apps[i]; b.ID == "" && strings.EqualFold(b.StorageKey(), a.StorageKey()) {
				b.Record = unused(b.Name, func(n string) bool { return records[n] })
			}
		}
	}
	s.Apps = append(s.Apps, a)
}

// unused is name, or name with the first number that makes it free. taken is
// asked in lower case.
func unused(name string, taken func(string) bool) string {
	if !taken(strings.ToLower(name)) {
		return name
	}
	base := appid.Label(name)
	for i := 2; ; i++ {
		if next := base + " " + strconv.Itoa(i); !taken(strings.ToLower(next)) {
			return next
		}
	}
}
