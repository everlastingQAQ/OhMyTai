package supervisor

// Suggested categories: which apps may be offered one, the list of them, and
// what the user says to it. What a program usually is comes from the table
// (programs), what is not to be offered again from suggestions.json
// (suggestfile). The offer is taken like any other change of the names, by
// NamesUpdate: one revision, one undo.

import (
	"cmp"
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/programs"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/suggestfile"
)

// suggestState is what the supervisor keeps of suggestions.json; s.mu guards it.
type suggestState struct {
	doc   suggestfile.Doc // never changed in place
	state string          // suggestfile.State…
}

// SuggestKeys names the apps a change of the offer is about.
type SuggestKeys struct {
	Keys []string `json:"keys"`
}

// SuggestionsView is the suggestions.read answer. Rev and NamesRev are what a
// names.update that takes or turns down the offer expects.
type SuggestionsView struct {
	Rev      uint64 `json:"rev"`
	NamesRev uint64 `json:"namesRev"`
	// State: of suggestions.json. What cannot be read makes no offer.
	State string       `json:"state"`
	Apps  []Suggestion `json:"apps"`
	// Declined were turned down. They are not offered again, and can still be
	// taken.
	Declined []Suggestion `json:"declined"`
}

// Suggestion is one app and the category it would be given.
type Suggestion struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Seconds  int64  `json:"seconds"`
	Row      bool   `json:"row"`
}

// offer is what may be done for one app.
type offer struct {
	category string
	row      bool
}

// offers is every app that the table knows and that reads 未分类 by nobody's
// choice, as far as can be told: by key, the turned-down ones among them.
//
// Somebody's choice is assumed where the user put the app into no category by
// hand, or where any of its records was written in one of the four categories
// only an app that was in one can have; "other" is also how no category is
// written, and says nothing. totals may be nil: then rows are judged without
// their records, and apps without a row not at all.
func offers(set settings.Settings, doc appnames.Doc, sug suggestfile.Doc, totals map[activity.AppKey]int64) map[string]offer {
	out := map[string]offer{}
	x := doc.Index()
	had := map[string]bool{}
	for k := range totals {
		if k.Category != activity.Other {
			had[x.Head(k.App)] = true
		}
	}
	consider := func(key, exe string, row bool) {
		// A name that is part of another app has no category of its own.
		if x.Head(key) != key || had[key] || sug.IsKept(key) {
			return
		}
		if category, ok := programs.Category(exe); ok && set.AsShipped(category) {
			out[key] = offer{category, row}
		}
	}
	rows := map[string]bool{}
	for _, a := range set.Apps {
		rows[a.StorageKey()] = true
		if a.Category == settings.Uncategorized && set.Allowed(a) {
			consider(a.StorageKey(), a.Exe, true)
		}
	}
	// An app that is only in the history has no executable to go by, unless
	// its key was made from the name of one. It reads 未分类 only when names.json
	// says nothing of it and the category its records are written in, "other",
	// is gone.
	if set.Known("Other") != settings.Uncategorized {
		return out
	}
	byKey := map[string]string{}
	for exe := range programs.All() {
		byKey[settings.App{ID: appid.Classic(exe, "", "").ID}.StorageKey()] = exe
	}
	for k := range totals {
		exe, ok := byKey[k.App]
		if !ok || rows[k.App] || x.Category(k.App) != "" ||
			slices.ContainsFunc(set.Apps, func(a settings.App) bool { return a.Policy == "Exclude" && a.SameExe(exe) }) {
			continue
		}
		consider(k.App, exe, false)
	}
	return out
}

func (s *Supervisor) suggestStore() *suggestfile.Store {
	path := s.d.SuggestionsPath
	if path == "" {
		path = filepath.Join(filepath.Dir(s.d.Settings.Path), suggestfile.FileName)
	}
	return &suggestfile.Store{Path: path, Now: s.d.Now, Write: s.d.SuggestionsWrite}
}

// loadSuggestions reads suggestions.json again.
func (s *Supervisor) loadSuggestions() {
	doc, state := s.suggestStore().Load()
	if state != suggestfile.StateOK {
		s.d.Logf("suggestions_file state=%s", state)
	}
	s.mu.Lock()
	s.sug = suggestState{doc: doc, state: state}
	s.mu.Unlock()
}

// saveSuggestions replaces what the file says. Only the loop calls it.
func (s *Supervisor) saveSuggestions(doc suggestfile.Doc) error {
	if err := s.suggestStore().Save(doc); err != nil {
		return err
	}
	s.mu.Lock()
	s.sug.doc = doc
	s.mu.Unlock()
	return nil
}

// keepUncategorized writes down that the user put these into no category, so
// that they are not offered one. It is written before the change itself: one
// note too many costs an offer, one too few goes against the user. A note that
// cannot be written does not hold up the change.
func (s *Supervisor) keepUncategorized(keys []string) {
	if len(keys) == 0 {
		return
	}
	s.mu.Lock()
	now := s.sug
	s.mu.Unlock()
	if !suggestfile.Writable(now.state) {
		return
	}
	next, err := now.doc.Keep(keys...)
	if err == nil && !next.Equal(now.doc) {
		err = s.saveSuggestions(next)
	}
	if err != nil {
		s.d.Logf("suggestions_file not_saved")
	}
}

// uncategorizedByHand are the rows that the patch puts into no category.
func uncategorizedByHand(before, after settings.Settings, p Patch) []string {
	was := map[string]string{}
	for _, a := range before.Apps {
		was[a.Key()] = a.Category
	}
	// Named in a move to 未分类, also one that was in none already.
	named := map[string]bool{}
	if p.Categories != nil && p.Categories.Category == settings.Uncategorized {
		for _, k := range p.Categories.Keys {
			named[k] = true
		}
	}
	var keys []string
	for _, a := range after.Apps {
		old, had := was[a.Key()]
		id := cmp.Or(a.ID, a.Exe) // as CategoryChange names a row
		if had && a.Category == settings.Uncategorized && (old != settings.Uncategorized || named[id]) {
			keys = append(keys, a.StorageKey())
		}
	}
	return keys
}

// SuggestionsRead lists what may be offered. It goes by the records as last
// counted, and passes over all history first when there is no count.
func (s *Supervisor) SuggestionsRead(ctx context.Context) (SuggestionsView, *ipc.Error) {
	_, zone := s.d.Zone.Current()
	r, e := s.reader(zone)
	if e != nil {
		return SuggestionsView{}, e
	}
	s.mu.Lock()
	var totals map[activity.AppKey]int64
	if s.names.gen == r.gen && !s.names.stale {
		totals = s.names.totals
	}
	s.mu.Unlock()
	if totals == nil {
		if totals, e = s.countTotals(ctx, r); e != nil {
			return SuggestionsView{}, e
		}
	}
	s.mu.Lock()
	ph, catalog, set, names, sug := s.st.Phase, s.catalog, s.set.Clone(), s.names, s.sug
	ready := s.settingsReady && s.gen == r.gen
	s.mu.Unlock()
	if !ready || catalog == nil {
		return SuggestionsView{}, ipc.Unavailable(ph)
	}
	out := SuggestionsView{Rev: set.Rev, NamesRev: names.rev, State: sug.state, Apps: []Suggestion{}, Declined: []Suggestion{}}
	if !suggestfile.Writable(sug.state) {
		return out, nil
	}
	found := offers(set, names.doc, sug.doc, totals)
	x := names.doc.Index()
	seconds := map[string]int64{}
	for k, n := range totals {
		seconds[x.Head(k.App)] += n
	}
	var targets []activity.Target
	for _, key := range slices.Sorted(maps.Keys(found)) {
		targets = append(targets, activity.Target{Kind: "app", Name: key})
	}
	shown := catalog.names(targets)
	for _, a := range set.Apps {
		shown = withName(shown, a.StorageKey(), a.Name)
	}
	for _, t := range targets {
		o := found[t.Name]
		app := Suggestion{Key: t.Name, Name: cmp.Or(shown[t.Name], t.Name), Category: o.category, Seconds: seconds[t.Name], Row: o.row}
		if sug.doc.IsDeclined(t.Name) {
			out.Declined = append(out.Declined, app)
		} else {
			out.Apps = append(out.Apps, app)
		}
	}
	for _, list := range [][]Suggestion{out.Apps, out.Declined} {
		slices.SortStableFunc(list, func(a, b Suggestion) int {
			return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
		})
	}
	return out, nil
}

func withName(names map[string]string, key, name string) map[string]string {
	if names == nil {
		names = map[string]string{}
	}
	names[key] = name
	return names
}
