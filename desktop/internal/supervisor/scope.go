package supervisor

import (
	"slices"
	"strings"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/lang"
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

// GroupChange applies one rule change to recorded apps among the names merged
// under Head, in one revision. Names without a row are not recorded any more.
//
// exclude is for every one of them: none is recorded after it. The others act
// on the apps named in Only and no others, so what starts to be recorded is
// what the page had named, whatever else was left out meanwhile. unexclude
// takes an exclude back: those apps are recorded as they were before, and what
// was never chosen is not chosen by it.
type GroupChange struct {
	Action string   `json:"action"` // exclude, restore, select or unexclude
	Head   string   `json:"head"`
	Only   []string `json:"only,omitempty"`
}

func (g GroupChange) apply(s *settings.Settings, x appnames.Index) bool {
	if g.Action != "exclude" && g.Action != "restore" && g.Action != "select" && g.Action != "unexclude" ||
		(g.Action == "exclude") != (len(g.Only) == 0) || x.Head(g.Head) != g.Head {
		return false
	}
	members := map[string]bool{g.Head: true}
	for _, key := range x.Merged(g.Head) {
		members[key] = true
	}
	left := map[string]bool{}
	for _, key := range g.Only {
		if !members[key] || left[key] {
			return false
		}
		left[key] = true
	}
	if g.Action == "unexclude" {
		for i, a := range s.Apps {
			if left[a.StorageKey()] && a.Policy == "Exclude" {
				s.Apps[i].Policy = "Standard"
				delete(left, a.StorageKey())
			}
		}
		return len(left) == 0
	}
	changed := false
	for _, a := range slices.Clone(s.Apps) {
		excluded := a.Policy == "Exclude"
		if !members[a.StorageKey()] || g.Action != "exclude" && !left[a.StorageKey()] ||
			g.Action == "exclude" && excluded || g.Action == "restore" && !excluded ||
			g.Action == "select" && (excluded || a.Source == "user") {
			continue
		}
		// Every one has a row, so no name is made up.
		if !(AppChange{Action: g.Action, ID: a.ID, Exe: a.Exe}).apply(s, lang.ZH) {
			return false
		}
		changed = true
	}
	return changed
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

// CategoryEdit adds, renames, recolours, removes or restores one of the
// user's categories. The page makes up the ID of a new one. "restore" takes a
// removal back: the name is the one that was kept, and Apps and At put the
// rest as it was.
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
	case "add", "restore":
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
	for _, present := range []bool{p.Apps != nil, p.Autostart != nil, p.Scope != nil, p.Change != nil, p.Categories != nil, p.Category != nil, p.Group != nil} {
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

// `l` is the language of the name made up where none is given.
func (c AppChange) apply(s *settings.Settings, l lang.Lang) bool {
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
	name, category := appid.Suggest(c.Exe, l)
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
	s.markUnsaved(true)
}

// The same during a timed pause: it must not go on into recording under the
// policy the edit meant to narrow. It has no end from here on, and the user is
// told as after a restart that held a change.
func (s *Supervisor) endOnEditFailure() {
	s.dropEnd()
	s.update(func(st *Status) {
		st.Held, st.Resumes = true, ""
		st.CaptureRev++
	})
	s.markUnsaved(true) // the next start takes no end from what is left on disk
}
