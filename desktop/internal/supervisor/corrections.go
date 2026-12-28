package supervisor

// The corrections made by hand (corrections.json). What one does to the time
// is the backend's to say (activity/correction), and the Store applies the
// list below everything that reads it. Here the list is kept, changed on
// request and laid over the Store, and what a change touched is announced as
// a write is.

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/correction"
	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/correctionfile"
	"ohmytai/desktop/internal/ipc"
)

// correctionsState is what the supervisor keeps of corrections.json; s.mu
// guards it.
type correctionsState struct {
	list  correction.List // never changed in place
	state string          // correctionfile.State…
	rev   uint64          // counts the changes of this run
}

// CorrectionView is one correction. App is the stored key of the app the time
// was given to and Name what that app is called; both empty: taken out.
type CorrectionView struct {
	ID    int64  `json:"id"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	App   string `json:"app"`
	Name  string `json:"name"`
	Made  int64  `json:"made"`
}

// CorrectionsView is the corrections.read answer, the oldest first.
type CorrectionsView struct {
	Rev         uint64           `json:"rev"`
	State       string           `json:"state"`
	Corrections []CorrectionView `json:"corrections"`
}

// CorrectedPart is a stretch of a day that a correction is in force on.
type CorrectedPart struct {
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	ID    int64  `json:"id"` // of the correction that shows
	App   string `json:"app"`
	Name  string `json:"name"`
	// Was is the name of the app that most of the time taken out was.
	Was string `json:"was,omitempty"`
}

// CorrectionsPatch is exactly one change. One change may hold several
// stretches, for a row of the page that has other apps' time between its own:
// they are made or undone together, all or none.
type CorrectionsPatch struct {
	Add  *AddCorrection `json:"add,omitempty"`
	Undo *int64         `json:"undo,omitempty"`
	// UndoMore are undone with Undo.
	UndoMore []int64 `json:"undoMore,omitempty"`
}

// AddCorrection takes [Start, End) out, or gives it to App; More likewise.
type AddCorrection struct {
	Start int64     `json:"start"`
	End   int64     `json:"end"`
	App   string    `json:"app,omitempty"`
	More  []Stretch `json:"more,omitempty"`
}

// Stretch is [Start, End) in Unix seconds.
type Stretch struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

// MostTogether bounds the stretches of one change; a request of the window
// holds that many.
const MostTogether = 1000

func (p CorrectionsPatch) ValidShape() bool {
	if (p.Add != nil) == (p.Undo != nil) {
		return false
	}
	if p.Add != nil {
		return len(p.UndoMore) == 0 && len(p.Add.More) < MostTogether
	}
	return len(p.UndoMore) < MostTogether
}

// CorrectionsResult tells the new revision and the corrections added or
// undone: ID, and More in the order they were asked for.
type CorrectionsResult struct {
	Rev  uint64  `json:"rev"`
	ID   int64   `json:"id"`
	More []int64 `json:"more,omitempty"`
}

// apply is the list with p made, and the corrections it added or took away.
// Nothing comes of a part of it: an error leaves the list as it was.
func (p CorrectionsPatch) apply(l correction.List, app string, category activity.Category, now int64) (correction.List, []correction.Correction, error) {
	var changed []correction.Correction
	var one correction.Correction
	var err error
	if p.Add != nil {
		// Each change has a second of its own as when it was made: by it, and
		// nothing else, what was made together is told apart.
		made := now
		for slices.ContainsFunc(l, func(c correction.Correction) bool { return c.Made == made }) {
			made++
		}
		for _, x := range append([]Stretch{{p.Add.Start, p.Add.End}}, p.Add.More...) {
			// A stretch may reach to the present and not beyond.
			if x.End > now {
				return nil, nil, correction.ErrInvalid
			}
			l, one, err = l.Add(correction.Correction{Start: x.Start, End: x.End, App: app, Category: string(category), Made: made})
			if err != nil {
				return nil, nil, err
			}
			changed = append(changed, one)
		}
		return l, changed, nil
	}
	for _, id := range append([]int64{*p.Undo}, p.UndoMore...) {
		l, one, err = l.Undo(id)
		if err != nil {
			return nil, nil, err
		}
		changed = append(changed, one)
	}
	return l, changed, nil
}

func (s *Supervisor) correctionsStore() *correctionfile.Store {
	path := s.d.CorrectionsPath
	if path == "" {
		path = filepath.Join(filepath.Dir(s.d.Settings.Path), correctionfile.FileName)
	}
	return &correctionfile.Store{Path: path, Now: s.d.Now, Write: s.d.CorrectionsWrite}
}

// loadCorrections reads corrections.json again, while no Store is open. What
// is wrong with it keeps nothing else from working.
func (s *Supervisor) loadCorrections() {
	list, state := s.correctionsStore().Load()
	if state != correctionfile.StateOK {
		s.d.Logf("corrections_file state=%s", state)
	}
	s.mu.Lock()
	s.corr = correctionsState{list: list, state: state, rev: s.corr.rev + 1}
	rev := s.corr.rev
	s.mu.Unlock()
	s.update(func(st *Status) { st.Corrections, st.CorrectionsRev = state, rev })
}

// overlayOf lays the list as the views need it: time recorded under any of the
// names merged into an app is already that app's, and keeps what is known of
// it, its website too.
func overlayOf(list correction.List, doc appnames.Doc) correction.Overlay {
	o := list.Overlay()
	if len(doc.Merges) == 0 {
		return o
	}
	x := doc.Index()
	return o.Treating(func(a, b string) bool { return x.Head(a) == x.Head(b) })
}

// correct lays the list over a Store that is about to be read.
func (s *Supervisor) correct(store *activity.Store) {
	s.mu.Lock()
	list, names := s.corr.list, s.names.doc
	s.mu.Unlock()
	if store != nil && len(list) > 0 {
		store.Correct(overlayOf(list, names))
	}
}

// shownApps names the apps that time was given to as the views do, by the app
// each has since become part of.
func shownApps(keys []string, x appnames.Index, catalog *registry) func(key string) string {
	var targets []activity.Target
	for _, k := range keys {
		if k != "" {
			targets = append(targets, activity.Target{Kind: "app", Name: x.Head(k)})
		}
	}
	names := catalog.names(targets)
	return func(key string) string {
		if key == "" {
			return ""
		}
		head := x.Head(key)
		return cmp.Or(names[head], head)
	}
}

func correctedParts(parts []correction.Part, x appnames.Index, catalog *registry) []CorrectedPart {
	if len(parts) == 0 {
		return nil
	}
	var keys []string
	for _, p := range parts {
		keys = append(keys, p.App, p.Was)
	}
	name := shownApps(keys, x, catalog)
	out := make([]CorrectedPart, len(parts))
	for i, p := range parts {
		out[i] = CorrectedPart{Start: p.Start, End: p.End, ID: p.ID, App: p.App, Name: name(p.App), Was: name(p.Was)}
	}
	return out
}

// CorrectionsRead lists what was corrected and can be undone.
func (s *Supervisor) CorrectionsRead() (CorrectionsView, *ipc.Error) {
	s.mu.Lock()
	ph, catalog, corr, x := s.st.Phase, s.catalog, s.corr, s.names.doc.Index()
	s.mu.Unlock()
	if !in(ph, readable...) || catalog == nil {
		return CorrectionsView{}, ipc.Unavailable(ph)
	}
	var keys []string
	for _, c := range corr.list {
		keys = append(keys, c.App)
	}
	name := shownApps(keys, x, catalog)
	out := CorrectionsView{Rev: corr.rev, State: corr.state, Corrections: []CorrectionView{}}
	for _, c := range corr.list {
		out.Corrections = append(out.Corrections, CorrectionView{ID: c.ID, Start: c.Start, End: c.End, App: c.App, Name: name(c.App), Made: c.Made})
	}
	return out, nil
}

// recipient finds the app that time is given to among those already known, and
// the category word its records go by: its row, names.json, else what most of
// its records were written with. It may pass over all history, so it runs on
// the caller's goroutine.
func (s *Supervisor) recipient(ctx context.Context, key string) (string, activity.Category, *ipc.Error) {
	s.mu.Lock()
	ph, catalog, set, doc, list := s.st.Phase, s.catalog, s.set.Clone(), s.names.doc, s.corr.list
	totals := s.names.totals
	if s.names.gen != s.gen {
		totals = nil
	}
	s.mu.Unlock()
	if !in(ph, Recording, Paused) || catalog == nil {
		return "", "", ipc.Unavailable(ph)
	}
	x := doc.Index()
	head := x.Head(key)
	for _, a := range set.Apps {
		if a.StorageKey() == head {
			return head, categoryOf(a.Category), nil
		}
	}
	if category := x.Category(head); category != "" {
		return head, categoryOf(category), nil
	}
	words := func(totals map[activity.AppKey]int64) map[activity.Category]int64 {
		out := map[activity.Category]int64{}
		for k, n := range totals {
			if x.Head(k.App) == head {
				out[k.Category] += n
			}
		}
		return out
	}
	found := words(totals)
	if len(found) == 0 {
		_, zone := s.d.Zone.Current()
		r, e := s.reader(zone)
		if e != nil {
			return "", "", e
		}
		if totals, e = s.countTotals(ctx, r); e != nil {
			return "", "", e
		}
		found = words(totals)
	}
	if len(found) > 0 {
		return head, mostOf(found), nil
	}
	// All of its time may have been given away or taken out since.
	for _, c := range slices.Backward(list) {
		if c.App == head {
			return head, activity.Category(c.Category), nil
		}
	}
	if len(x.Merged(head)) > 0 {
		return head, activity.Other, nil
	}
	return "", "", ipc.E(ipc.CodeInvalid, false)
}

// CorrectionsUpdate makes one change, corrections or their undoing: saved whole
// or not at all, then in force for everything that is read.
func (c Control) CorrectionsUpdate(rev uint64, p CorrectionsPatch) (CorrectionsResult, *ipc.Error) {
	s := c.sup
	if !p.ValidShape() {
		return CorrectionsResult{}, ipc.E(ipc.CodeBadRequest, false)
	}
	var app string
	var category activity.Category
	if p.Add != nil && p.Add.App != "" {
		var e *ipc.Error
		if app, category, e = s.recipient(c.request, p.Add.App); e != nil {
			return CorrectionsResult{}, e
		}
	}
	v, e := c.call(func() (any, *ipc.Error) {
		s.mu.Lock()
		ph, corr, store, gen, names := s.st.Phase, s.corr, s.store, s.gen, s.names.doc
		s.mu.Unlock()
		if !in(ph, Recording, Paused) || store == nil {
			return nil, ipc.Unavailable(ph)
		}
		if rev != corr.rev {
			return nil, &ipc.Error{Code: ipc.CodeConflict, Extra: map[string]any{"correctionsRev": corr.rev}}
		}
		// A file of a later version, or one that cannot be read, stays as it is.
		if !correctionfile.Writable(corr.state) {
			return nil, ipc.E(ipc.CodeStorage, false)
		}
		list, changed, err := p.apply(corr.list, app, category, s.d.Now().Unix())
		switch {
		case errors.Is(err, correction.ErrFull):
			return nil, ipc.E(ipc.CodeTooLarge, false)
		case err != nil:
			return nil, ipc.E(ipc.CodeInvalid, false)
		}
		if revoked := c.expired(); revoked != nil {
			return nil, revoked
		}
		if err := s.correctionsStore().Save(list); err != nil {
			if errors.Is(err, correction.ErrFull) {
				return nil, ipc.E(ipc.CodeTooLarge, false)
			}
			s.d.Logf("corrections_file save=failed")
			return nil, ipc.E(ipc.CodeStorage, true)
		}
		// The Store first: a count that starts after the new revision is seen
		// must read the new figures, or it would be kept as current.
		version := store.Correct(overlayOf(list, names))
		s.mu.Lock()
		s.corr = correctionsState{list: list, rev: corr.rev + 1}
		// The counted totals are of the time as it was before.
		s.names.stale = true
		s.mu.Unlock()
		out := CorrectionsResult{Rev: corr.rev + 1, ID: changed[0].ID}
		for _, c := range changed[1:] {
			out.More = append(out.More, c.ID)
		}
		s.update(func(st *Status) { st.Corrections, st.CorrectionsRev = "", out.Rev })
		if s.d.OnChange != nil {
			for _, c := range changed {
				s.d.OnChange(collector.Change{Start: time.Unix(c.Start, 0), End: time.Unix(c.End, 0), DataVersion: version}, gen)
			}
		}
		return out, nil
	})
	if e != nil {
		return CorrectionsResult{}, e
	}
	return v.(CorrectionsResult), nil
}
