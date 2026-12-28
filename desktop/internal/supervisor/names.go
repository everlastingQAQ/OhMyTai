package supervisor

// The user's names for history (names.json): which recorded names are one app,
// and the categories of those without a row. They are applied here, where a day
// or the list of names leaves the store, so that every view and the CSV agree.
// Recording knows nothing of them.

import (
	"cmp"
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/suggestfile"
)

// Rows taken by one piece of the pass over all history: a write waits no
// longer than for one.
const totalsPiece = 20000

// maxKeys bounds the names one change may name.
const maxKeys = 512

// namesState is what the supervisor keeps of names.json; s.mu guards it.
type namesState struct {
	doc   appnames.Doc // never changed in place
	state string       // appnames.State…
	rev   uint64       // counts the changes of this run
	undo  *namesUndo
	// totals are the counted seconds per stored name and category, of the
	// store generation gen. Kept only while a window is there to ask.
	totals map[activity.AppKey]int64
	gen    uint64
	// stale: a correction has been made or undone since they were counted.
	// They are not shown as counted, and still say what an app's records are.
	stale bool
}

// namesUndo takes back the change after which rev was token.
type namesUndo struct {
	token uint64
	doc   appnames.Doc
	// categories of rows that the change moved, by storage key, and the
	// settings revision it left; empty when it moved none.
	categories map[string]string
	setRev     uint64
	// declined: the suggestions that the change turned down. docMoved: it
	// changed names.json too.
	declined []string
	docMoved bool
}

// NamesView is the names.read answer.
type NamesView struct {
	Rev      uint64 `json:"rev"` // of the settings
	NamesRev uint64 `json:"namesRev"`
	// Counted: the list has every name of the history, with its time. Without
	// that it has the recorded apps and what names.json mentions.
	Counted bool      `json:"counted"`
	State   string    `json:"state"`
	Apps    []AppName `json:"apps"`
}

// AppName is one app as the user knows it, the most used first.
type AppName struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Seconds int64  `json:"seconds"`
	// Row: it has a row in the settings, which says its category and rules.
	Row bool `json:"row"`
	// Category is what names.json gives an app without a row, else empty.
	// Stored is what most of its records were written with.
	Category string     `json:"category"`
	Stored   string     `json:"stored"`
	Parts    []NamePart `json:"parts"` // the other names merged into it
	// Earlier are the merged apps among these names that taking it apart gives
	// back, each by its keys, its own first.
	Earlier [][]string `json:"earlier"`
}

// NamePart is one of the merged names.
type NamePart struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Seconds int64  `json:"seconds"`
	Row     bool   `json:"row"`
}

// NamesPatch is exactly one change; Suggest and Decline may come together as
// one.
type NamesPatch struct {
	Categorize *CategorizeNames `json:"categorize,omitempty"`
	Merge      *MergeNames      `json:"merge,omitempty"`
	Split      *SplitNames      `json:"split,omitempty"`
	// Suggest gives these the category offered for each (suggestions.read);
	// Decline turns the offer down.
	Suggest *SuggestKeys `json:"suggest,omitempty"`
	Decline *SuggestKeys `json:"decline,omitempty"`
	Undo    *uint64      `json:"undo,omitempty"`
}

type CategorizeNames struct {
	Keys     []string `json:"keys"`
	Category string   `json:"category"`
}

type MergeNames struct {
	Head  string   `json:"head"`
	Names []string `json:"names"`
}

type SplitNames struct {
	Head string `json:"head"`
}

func (p NamesPatch) ValidShape() bool {
	count := 0
	for _, present := range []bool{p.Categorize != nil, p.Merge != nil, p.Split != nil, p.Suggest != nil, p.Decline != nil, p.Undo != nil} {
		if present {
			count++
		}
	}
	return count == 1 || count == 2 && p.Suggest != nil && p.Decline != nil
}

// NamesResult tells the new revisions; Undo takes the change back while it is
// the last one, and is zero when there is nothing to take back.
type NamesResult struct {
	Rev      uint64 `json:"rev"`
	NamesRev uint64 `json:"namesRev"`
	Undo     uint64 `json:"undo"`
}

func (s *Supervisor) namesStore() *appnames.Store {
	path := s.d.NamesPath
	if path == "" {
		path = filepath.Join(filepath.Dir(s.d.Settings.Path), appnames.FileName)
	}
	return &appnames.Store{Path: path, Now: s.d.Now, Write: s.d.NamesWrite}
}

// loadNames reads names.json again. What is wrong with it keeps nothing else
// from working.
func (s *Supervisor) loadNames() {
	doc, state := s.namesStore().Load()
	if state != appnames.StateOK {
		s.d.Logf("names_file state=%s", state)
	}
	s.mu.Lock()
	s.names = namesState{doc: doc, state: state, rev: s.names.rev + 1}
	rev := s.names.rev
	s.mu.Unlock()
	s.update(func(st *Status) { st.Names, st.NamesRev = state, rev })
}

func (s *Supervisor) namesIndex() appnames.Index {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.names.doc.Index()
}

// present makes a day as stored into the day as shown.
func present(d *dayview.Day, x appnames.Index, catalog *registry) {
	presentIn(d, x, catalog, catalog.tongue())
}

// presentIn is present with the names made up for apps in l.
func presentIn(d *dayview.Day, x appnames.Index, catalog *registry, l lang.Lang) {
	x.Fold(d, catalog.row)
	catalog.relabelIn(d, l)
}

// ForgetNames lets the counted totals go, as when no window is left.
func (s *Supervisor) ForgetNames() {
	s.mu.Lock()
	s.names.totals = nil
	s.mu.Unlock()
}

// count passes over all history, a piece at a time.
func (r dayReader) count(ctx context.Context) (map[activity.AppKey]int64, *ipc.Error) {
	s := r.s
	sums := map[activity.AppKey]int64{}
	for from, done := activity.TotalsFrom, false; !done; {
		type piece struct {
			sums map[activity.AppKey]int64
			next int64
			done bool
		}
		// A piece adds to a map of its own: a read given up may still be going.
		v, err := r.gate.read(ctx, func(c context.Context) (any, error) {
			p := piece{sums: map[activity.AppKey]int64{}}
			var err error
			p.next, p.done, err = r.store.Totals(c, from, totalsPiece, p.sums)
			return p, err
		})
		if err != nil {
			return nil, s.readError(err)
		}
		p := v.(piece)
		for k, n := range p.sums {
			sums[k] += n
		}
		from, done = p.next, p.done
	}
	return sums, nil
}

// countTotals counts all history and keeps the result. A correction made while
// it counted leaves a sum of two states, so it counts again.
func (s *Supervisor) countTotals(ctx context.Context, r dayReader) (map[activity.AppKey]int64, *ipc.Error) {
	for try := 1; ; try++ {
		s.mu.Lock()
		before := s.corr.rev
		s.mu.Unlock()
		sums, e := r.count(ctx)
		if e != nil {
			return nil, e
		}
		s.mu.Lock()
		same := s.corr.rev == before
		if s.gen == r.gen {
			s.names.totals, s.names.gen, s.names.stale = sums, r.gen, !same
		}
		s.mu.Unlock()
		if same || try == 3 {
			return sums, nil
		}
	}
}

// NamesRead lists the apps the user knows. With count it passes over all
// history first; otherwise it uses what was counted before, if anything.
func (s *Supervisor) NamesRead(ctx context.Context, count bool) (NamesView, *ipc.Error) {
	_, zone := s.d.Zone.Current()
	r, e := s.reader(zone)
	if e != nil {
		return NamesView{}, e
	}
	if count {
		if _, e := s.countTotals(ctx, r); e != nil {
			return NamesView{}, e
		}
	}
	s.mu.Lock()
	ph, catalog, set, names, gen := s.st.Phase, s.catalog, s.set.Clone(), s.names, s.gen
	ready := s.settingsReady && gen == r.gen
	s.mu.Unlock()
	if !ready || catalog == nil {
		return NamesView{}, ipc.Unavailable(ph)
	}
	totals := names.totals
	if names.gen != gen || names.stale {
		totals = nil
	}
	return listNames(set, names, totals, catalog), nil
}

// listNames folds rows, counted names and names.json into one list of apps.
func listNames(set settings.Settings, names namesState, totals map[activity.AppKey]int64, catalog *registry) NamesView {
	out := NamesView{Rev: set.Rev, NamesRev: names.rev, Counted: totals != nil, State: names.state, Apps: []AppName{}}
	rows := map[string]bool{}
	seconds, stored := map[string]int64{}, map[string]map[activity.Category]int64{}
	keys := map[string]bool{}
	for _, a := range set.Apps {
		rows[a.StorageKey()], keys[a.StorageKey()] = true, true
	}
	for k, n := range totals {
		keys[k.App] = true
		seconds[k.App] += n
		if stored[k.App] == nil {
			stored[k.App] = map[activity.Category]int64{}
		}
		stored[k.App][k.Category] += n
	}
	for k := range names.doc.Names {
		keys[k] = true
	}
	for _, m := range names.doc.Merges {
		keys[m.Head] = true
		for _, k := range m.Names {
			keys[k] = true
		}
	}
	x := names.doc.Index()
	var all, heads []activity.Target
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		all = append(all, activity.Target{Kind: "app", Name: k})
		if x.Head(k) == k {
			heads = append(heads, all[len(all)-1])
		}
	}
	// The same names as in the views; a part is called as it would be by itself.
	shown := catalog.names(all)
	for _, t := range heads {
		k := t.Name
		app := AppName{Key: k, Name: cmp.Or(shown[k], k), Seconds: seconds[k], Row: rows[k] || catalog.row(k), Parts: []NamePart{}, Earlier: [][]string{}}
		for _, was := range x.Earlier(k) {
			app.Earlier = append(app.Earlier, append([]string{was.Head}, was.Names...))
		}
		words := maps.Clone(stored[k])
		if words == nil {
			words = map[activity.Category]int64{}
		}
		counted := len(words) > 0
		for _, part := range x.Merged(k) {
			app.Parts = append(app.Parts, NamePart{Key: part, Name: cmp.Or(shown[part], part), Seconds: seconds[part], Row: rows[part]})
			app.Seconds += seconds[part]
			if !counted {
				for c, n := range stored[part] {
					words[c] += n
				}
			}
		}
		if !app.Row {
			app.Category = x.Category(k)
			app.Stored = set.Known(settings.StoredCategory(string(mostOf(words))))
		}
		out.Apps = append(out.Apps, app)
	}
	slices.SortStableFunc(out.Apps, func(a, b AppName) int {
		return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out
}

// mostOf is the word with the most seconds, the first of equals.
func mostOf(words map[activity.Category]int64) activity.Category {
	var best activity.Category
	var most int64
	for c, n := range words {
		if n > most || n == most && c < best {
			best, most = c, n
		}
	}
	return best
}

// NamesUpdate changes names.json, and with it the categories of rows where a
// selection has both kinds: one change, saved whole or not at all.
func (c Control) NamesUpdate(rev, namesRev uint64, p NamesPatch) (NamesResult, *ipc.Error) {
	s := c.sup
	v, e := c.call(func() (any, *ipc.Error) {
		s.mu.Lock()
		ph, catalog, set, names, sug := s.st.Phase, s.catalog, s.set.Clone(), s.names, s.sug
		list, store := s.corr.list, s.store
		totals := names.totals
		if names.gen != s.gen {
			totals = nil
		}
		s.mu.Unlock()
		if !in(ph, Recording, Paused) || catalog == nil {
			return nil, ipc.Unavailable(ph)
		}
		if rev != set.Rev || namesRev != names.rev {
			return nil, &ipc.Error{Code: ipc.CodeConflict, Extra: map[string]any{"rev": set.Rev, "namesRev": names.rev}}
		}
		if !p.ValidShape() {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		// A file of a later version, or one that cannot be read, stays as it is.
		if !appnames.Writable(names.state) {
			return nil, ipc.E(ipc.CodeStorage, false)
		}
		change, ok := planNames(set, names, sug, totals, p)
		if !ok {
			return nil, ipc.E(ipc.CodeInvalid, false)
		}
		if revoked := c.expired(); revoked != nil {
			return nil, revoked
		}
		s.keepUncategorized(change.kept)
		saved, err := s.saveNames(change)
		if err != nil {
			return nil, ipc.E(ipc.CodeStorage, true)
		}
		// Which names are one app says whose a corrected stretch already is.
		// The Store has it before anything says that the names moved.
		regrouped := len(list) > 0 && store != nil && !names.doc.SameGroups(change.doc)
		if regrouped {
			store.Correct(overlayOf(list, change.doc))
		}
		s.mu.Lock()
		s.names.doc, s.names.rev, s.names.undo = change.doc, names.rev+1, nil
		if regrouped {
			// The figures read differently, and what was counted is of before.
			s.corr.rev++
			s.names.stale = true
		}
		correctionsRev := s.corr.rev
		out := NamesResult{Rev: saved.Rev, NamesRev: s.names.rev}
		if p.Undo == nil {
			change.undo.token, change.undo.setRev = s.names.rev, saved.Rev
			s.names.undo, out.Undo = &change.undo, s.names.rev
		}
		s.set = saved
		s.mu.Unlock()
		if change.settings != nil {
			s.clearUnsaved()
		}
		s.update(func(st *Status) {
			st.NamesRev = out.NamesRev
			if regrouped {
				st.CorrectionsRev = correctionsRev
			}
			s.applySettingsLocked(st, saved)
		})
		return out, nil
	})
	if e != nil {
		return NamesResult{}, e
	}
	return v.(NamesResult), nil
}

// namesChange is what a patch comes to, before anything is written.
type namesChange struct {
	doc      appnames.Doc
	docMoves bool
	current  settings.Settings
	settings *settings.Settings // nil: no row moves
	undo     namesUndo
	sug      *suggestfile.Doc // nil: suggestions.json stays
	kept     []string         // put into no category by this change
}

func planNames(set settings.Settings, names namesState, sug suggestState, totals map[activity.AppKey]int64, p NamesPatch) (namesChange, bool) {
	out := namesChange{doc: names.doc, current: set, undo: namesUndo{doc: names.doc, categories: map[string]string{}}}
	rows := map[string]int{}
	for i, a := range set.Apps {
		rows[a.StorageKey()] = i
	}
	x := names.doc.Index()
	move := func(i int, category string) {
		if set.Apps[i].Category == category {
			return
		}
		if out.settings == nil {
			next := set.Clone()
			out.settings = &next
		}
		out.undo.categories[set.Apps[i].StorageKey()] = set.Apps[i].Category
		out.settings.Apps[i].Category = category
	}
	validKeys := func(keys []string) bool {
		seen := map[string]bool{}
		for _, k := range keys {
			if !settings.ValidName(k) || seen[k] {
				return false
			}
			seen[k] = true
		}
		return len(keys) > 0 && len(keys) <= maxKeys
	}
	switch {
	case p.Categorize != nil:
		category := p.Categorize.Category
		if !validKeys(p.Categorize.Keys) || category != settings.Uncategorized && set.Known(category) != category {
			return out, false
		}
		var others []string
		for _, k := range p.Categorize.Keys {
			if category == settings.Uncategorized {
				out.kept = append(out.kept, x.Head(k))
			}
			if i, ok := rows[x.Head(k)]; ok {
				move(i, category)
			} else {
				others = append(others, k)
			}
		}
		if len(others) > 0 {
			out.doc, out.docMoves = names.doc.Categorize(others, category), true
		}
	case p.Merge != nil:
		head, parts := p.Merge.Head, p.Merge.Names
		if !settings.ValidName(head) || !validKeys(parts) {
			return out, false
		}
		category := ""
		if _, row := rows[head]; !row {
			// An app with a row is the one that goes on: it has the icon, the
			// category and the rules for what is recorded.
			for _, k := range parts {
				for _, k := range append([]string{k}, x.Merged(k)...) {
					if _, ok := rows[k]; ok {
						return out, false
					}
				}
			}
			// A part that leads takes over from the app it was part of.
			if category = x.Category(x.Head(head)); category == "" {
				words := map[activity.Category]int64{}
				for k, n := range totals {
					if k.App == head {
						words[k.Category] += n
					}
				}
				category = set.Known(settings.StoredCategory(string(mostOf(words))))
			}
		}
		doc, err := names.doc.Join(head, parts, category)
		if err != nil {
			return out, false
		}
		out.doc, out.docMoves = doc, true
	case p.Split != nil:
		doc, err := names.doc.Split(p.Split.Head)
		if err != nil {
			return out, false
		}
		out.doc, out.docMoves = doc, true
	case p.Suggest != nil:
		if !validKeys(p.Suggest.Keys) || !suggestfile.Writable(sug.state) {
			return out, false
		}
		offered := offers(set, names.doc, sug.doc, totals)
		// Those not taken are turned down with it, all of it or none.
		if p.Decline != nil && (!validKeys(p.Decline.Keys) || !validKeys(slices.Concat(p.Suggest.Keys, p.Decline.Keys)) || !out.turnDown(offered, sug.doc, p.Decline.Keys)) {
			return out, false
		}
		for _, k := range p.Suggest.Keys {
			o, ok := offered[k]
			switch {
			case !ok:
				return out, false
			case o.row:
				move(rows[k], o.category)
			default:
				out.doc, out.docMoves = out.doc.Categorize([]string{k}, o.category), true
			}
		}
	case p.Decline != nil:
		if !validKeys(p.Decline.Keys) || !suggestfile.Writable(sug.state) {
			return out, false
		}
		if !out.turnDown(offers(set, names.doc, sug.doc, totals), sug.doc, p.Decline.Keys) {
			return out, false
		}
	case p.Undo != nil:
		u := names.undo
		if u == nil || u.token != *p.Undo || u.token != names.rev || len(u.categories) > 0 && u.setRev != set.Rev {
			return out, false
		}
		for k, category := range u.categories {
			i, ok := rows[k]
			if !ok {
				return out, false
			}
			move(i, category)
		}
		if len(u.declined) > 0 {
			next := sug.doc.Undecline(u.declined...)
			out.sug = &next
		}
		if len(u.declined) == 0 || u.docMoved {
			out.doc, out.docMoves = u.doc, true
		}
	}
	out.undo.docMoved = out.docMoves
	return out, true
}

// turnDown adds to the change that these, all of them offered and none turned
// down before, are turned down.
func (c *namesChange) turnDown(offered map[string]offer, doc suggestfile.Doc, keys []string) bool {
	for _, k := range keys {
		if _, ok := offered[k]; !ok || doc.IsDeclined(k) {
			return false
		}
	}
	next, err := doc.Decline(keys...)
	if err != nil {
		return false
	}
	c.sug, c.undo.declined = &next, keys
	return true
}
