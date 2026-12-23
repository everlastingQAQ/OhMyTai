package supervisor

import (
	"slices"
	"strings"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/settings"
)

// Commands operate on one identity. Source, stored keys, consent time and
// the rest of the registry are never supplied by the page.
type AppChange struct {
	Action   string `json:"action"`
	ID       string `json:"id"`
	Exe      string `json:"exe"`
	Name     string `json:"name,omitempty"`
	Category string `json:"category,omitempty"`
}

// CategoryChange moves many apps as one revision. No rule,
// source, identity or alias is writable through this path.
type CategoryChange struct {
	Keys     []string `json:"keys"`
	Category string   `json:"category"`
}

func (c CategoryChange) apply(s *settings.Settings) bool {
	if len(c.Keys) == 0 || len(c.Keys) > 512 || c.Category == "" {
		return false
	}
	wanted := map[string]bool{}
	for _, k := range c.Keys {
		if k == "" || wanted[k] {
			return false
		}
		wanted[k] = true
	}
	for i, a := range s.Apps {
		key := a.ID
		if key == "" {
			key = a.Exe
		}
		if wanted[key] {
			s.Apps[i].Category = c.Category
			delete(wanted, key)
		}
	}
	// The caller validates the entire candidate before any save.
	return len(wanted) == 0
}

// CategoryEdit adds, renames, recolours or removes one of the user's
// categories. The page makes up the ID of a new one. Apps and At let it take
// a removal back exactly.
type CategoryEdit struct {
	Action string   `json:"action"`
	ID     string   `json:"id"`
	Name   string   `json:"name,omitempty"`
	Colour string   `json:"colour,omitempty"`
	Apps   []string `json:"apps,omitempty"`
	At     *int     `json:"at,omitempty"`
}

func (c CategoryEdit) apply(s *settings.Settings) bool {
	i := slices.IndexFunc(s.Categories, func(x settings.Category) bool { return x.ID == c.ID })
	row := settings.Category{ID: c.ID, Name: c.Name, Colour: c.Colour}
	// The caller validates names, colours and IDs with the whole candidate.
	switch c.Action {
	case "add":
		at := len(s.Categories)
		if c.At != nil {
			at = *c.At
		}
		if at < 0 || at > len(s.Categories) {
			return false
		}
		s.Categories = slices.Insert(s.Categories, at, row)
		return len(c.Apps) == 0 || CategoryChange{c.Apps, c.ID}.apply(s)
	case "edit":
		if i < 0 || c.Apps != nil || c.At != nil {
			return false
		}
		s.Categories[i] = row
	case "remove":
		if i < 0 || c.Name != "" || c.Colour != "" || c.Apps != nil || c.At != nil {
			return false
		}
		s.Categories = slices.Delete(s.Categories, i, i+1)
		for j := range s.Apps {
			if s.Apps[j].Category == c.ID {
				s.Apps[j].Category = settings.Uncategorized
			}
		}
	default:
		return false
	}
	return true
}

type ScopePatch struct {
	Mode   string `json:"mode"`
	Accept int    `json:"accept,omitempty"`
}

func (p Patch) ValidShape() bool {
	count := 0
	for _, present := range []bool{p.Apps != nil, p.Autostart != nil, p.Scope != nil, p.Change != nil, p.Categories != nil, p.Category != nil} {
		if present {
			count++
		}
	}
	return count == 1
}

func (p ScopePatch) apply(s *settings.Settings) bool {
	if p.Mode == s.Mode || (p.Mode != settings.Automatic && p.Mode != settings.Selected) {
		return false
	}
	if p.Mode == settings.Automatic && s.Consent.Granted {
		if p.Accept != settings.ConsentTextVersion {
			return false
		}
		// Keep the original beginning of history and the pause preference.
		s.Consent.TextVersion = settings.ConsentTextVersion
	} else if p.Accept != 0 {
		return false
	}
	s.Mode = p.Mode
	return true
}

func (c AppChange) apply(s *settings.Settings) bool {
	if c.Action != "edit" && (c.Category != "" || c.Name != "" && c.Action != "exclude" && c.Action != "select") {
		return false
	}
	if c.ID == "" {
		if settings.ValidExe(c.Exe) != nil {
			return false
		}
	} else if !(appid.Identity{ID: c.ID, Exe: c.Exe}).Valid() {
		return false
	}
	if c.Action == "select" && s.Mode != settings.Selected {
		return false
	}
	used := map[string]bool{}
	for i := range s.Apps {
		row := &s.Apps[i]
		used[strings.ToLower(row.Name)] = true
		if c.ID != row.ID || c.ID == "" && !row.SameExe(c.Exe) {
			continue
		}
		switch c.Action {
		case "edit":
			if !settings.ValidName(c.Name) || c.Category == "" {
				return false
			}
			if row.ID == "" && row.Record == "" && row.Name != c.Name {
				row.Record = row.Name
			}
			row.Name, row.Category = c.Name, c.Category
		case "exclude":
			row.Policy = "Exclude"
		case "restore":
			if row.Policy != "Exclude" {
				return false
			}
			row.Policy = "Standard"
			if s.Mode == settings.Selected {
				row.Source = "user"
			}
		case "select":
			if row.Policy == "Exclude" {
				return false
			}
			row.Source = "user"
		default:
			return false
		}
		return true
	}
	if c.ID == "" || c.Action != "select" && c.Action != "exclude" || c.ID[0] != 'p' && appid.SharedHost(c.Exe) {
		return false
	}
	name, category := appid.Suggest(c.Exe)
	category = s.Known(category)
	if c.Name != "" {
		if !settings.ValidName(c.Name) {
			return false
		}
		name = c.Name
	}
	policy := "Standard"
	if c.Action == "exclude" {
		policy = "Exclude"
	}
	s.Apps = append(s.Apps, settings.App{ID: c.ID, Exe: c.Exe, Name: uniqueName(name, c.ID, used), Category: category, Policy: policy, Source: "user"})
	return true
}

// Fail closed if a restrictive edit cannot be committed. Keep the old
// policy but stay paused until the user verifies it and explicitly resumes.
func (s *Supervisor) pauseOnEditFailure() {
	s.update(func(st *Status) {
		s.set.Paused = true
		st.Paused, st.Phase = true, Paused
		st.CaptureRev++
	})
	s.markUnsaved()
}
