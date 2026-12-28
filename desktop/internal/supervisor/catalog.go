package supervisor

import (
	"strconv"
	"strings"
	"sync"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/settings"
)

// Verified approvals are immutable within a single registry. Do not retain
// a process handle, path, or raw version resources here.
type approval struct {
	id        appid.Identity
	name, key string
	rule      activity.Rule
}

// One registry per Store generation. Policies are frozen. Uncommitted keys
// are private to the writer and sampler. No discovery is saved, published to
// the page, or offered for enrichment until the first durable winning span.
type registry struct {
	scope    settings.Settings
	stopped  string // common anonymous exclusion key, never a program name
	owners   map[string]string
	byID     map[string]settings.App
	allowed  map[string]bool // precomputed iconAllowed keys already in byID
	byExe    map[string][]settings.App
	inspect  appid.Inspect
	signal   chan<- struct{}
	onLocate func(policyKey string, src artSource) // non-blocking; called outside r.mu for allowed byID entries only

	mu        sync.Mutex
	pending   map[string]settings.App
	confirmed []settings.App
	labels    map[string]string
	used      map[string]bool
	locators  map[string]artSource
	// The pump calls resolve serially. Never cache a failed, excluded,
	// package-hosted or unverified result.
	verified map[appid.Locator]approval
	// language words the names made up here (labels.go); nil: Chinese.
	language func() lang.Lang
}

func newRegistry(s settings.Settings, inspect appid.Inspect, signal chan<- struct{}) *registry {
	if inspect == nil {
		inspect = appid.InspectProcess
	}
	r := &registry{
		scope: s, inspect: inspect, signal: signal,
		owners: make(map[string]string), stopped: "OMT-Excluded",
		byID: make(map[string]settings.App), allowed: make(map[string]bool), byExe: make(map[string][]settings.App),
		pending: make(map[string]settings.App), labels: make(map[string]string),
		used: make(map[string]bool), locators: make(map[string]artSource), verified: make(map[appid.Locator]approval),
	}
	for _, a := range s.Apps {
		r.byID[a.Key()] = a
		if iconAllowed(s, a) {
			r.allowed[a.Key()] = true
		}
		k := appid.Canonical(a.Exe)
		r.byExe[k] = append(r.byExe[k], a)
		r.owners[strings.ToLower(a.StorageKey())] = a.Key()
		r.labels[a.StorageKey()] = a.Name
		r.used[strings.ToLower(a.Name)] = true
	}
	for n := 2; r.owners[strings.ToLower(r.stopped)] != ""; n++ {
		r.stopped = "OMT-Excluded-" + strconv.Itoa(n)
	}
	return r
}

func appRule(s settings.Settings, a settings.App) activity.Rule {
	p := activity.Standard
	if !s.Allowed(a) {
		p = activity.Exclude
	}
	return activity.Rule{Policy: p, Category: categoryOf(a.Category)}
}

// A weak rule is explicitly basename-wide. With a precise exclusion,
// differing identity sources (or a failed resource lookup) cannot prove a
// namesake safe. Two distinct full package IDs can.
func (r *registry) lookup(i appid.Identity) (a settings.App, ok bool) {
	if !r.scope.Authorized() || !i.Valid() || appid.SharedHost(i.Exe) && i.ID[0] != 'p' {
		return
	}
	a, known := r.byID[i.ID]
	if known && !r.scope.Allowed(a) {
		return a, false
	}
	var broad settings.App
	for _, row := range r.byExe[appid.Canonical(i.Exe)] {
		if i.Exe == "" {
			break
		}
		kind := row.Key()[0]
		if row.Policy == "Exclude" && (kind == 'x' || kind != i.ID[0]) {
			return row, false
		}
		if kind == 'x' && row.Source == "user" {
			broad = row
		}
	}
	if known {
		return a, true
	}
	if broad.Name != "" {
		return broad, r.scope.Allowed(broad)
	}
	if r.scope.Mode != settings.Automatic || appid.SystemShell(i.Exe) {
		return settings.App{}, false
	}
	// Kept from here on, so in the language of the first use.
	name, category := appid.Suggest(i.Exe, r.tongue())
	return settings.App{ID: i.ID, Exe: i.Exe, Name: name, Category: category, Policy: "Standard", Source: "catalog"}, true
}

func (r *registry) resolve(f collector.Foreground) (string, activity.Rule) {
	if !r.scope.Authorized() {
		return "", activity.Rule{}
	}
	proc := appid.Locator{PID: f.PID, Born: f.Born}
	if old, ok := r.verified[proc]; ok {
		if f.Executable == old.id.Exe {
			r.mu.Lock()
			r.locate(old.key, old.id, proc)
			r.mu.Unlock()
			if r.onLocate != nil && r.allowed[old.key] {
				r.onLocate(old.key, artSource{id: old.id, loc: proc})
			}
			return old.name, old.rule
		}
		// A spelling change can cross an exclusion boundary even for
		// Unicode case-fold equivalents. Require fresh process evidence.
		delete(r.verified, proc)
	}
	id, loc := r.inspect(appid.Process{Window: f.HWND, Handle: f.Handle, Locator: proc, Exe: f.Executable, Image: f.Image})
	a, ok := r.lookup(id)
	if !ok {
		if a.Policy == "Exclude" {
			// Reuse the existing anonymous exclusion reason without
			// sharing the EXE, wanted identity or configured alias.
			return r.stopped, activity.Rule{Policy: activity.Exclude}
		}
		return "", activity.Rule{}
	}
	key, policyKey := a.StorageKey(), a.Key()
	if owner := r.owners[strings.ToLower(key)]; owner != "" && owner != policyKey {
		// A legacy free-form name may coincide with a generated key.
		return "", activity.Rule{}
	}
	r.mu.Lock()
	if _, known := r.labels[key]; !known {
		if _, staged := r.pending[key]; !staged && len(r.pending) >= 4096 {
			r.mu.Unlock()
			return "", activity.Rule{}
		}
		r.pending[key] = a
	}
	rule := appRule(r.scope, a)
	var located bool
	if loc.PID != 0 && loc.Born != 0 {
		r.locate(policyKey, id, loc)
		located = true
		if id.ID[0] != 'p' && loc == proc && f.Executable == id.Exe {
			if len(r.verified) >= 128 {
				clear(r.verified)
			}
			r.verified[proc] = approval{id: id, name: key, key: policyKey, rule: rule}
		}
	}
	r.mu.Unlock()
	if located && r.onLocate != nil && r.allowed[policyKey] {
		r.onLocate(policyKey, artSource{id: id, loc: loc})
	}
	return key, rule
}

// Called with r.mu held. Multiple PIDs can share one app's artwork.
func (r *registry) locate(key string, id appid.Identity, loc appid.Locator) {
	if _, seen := r.locators[key]; !seen && len(r.locators) >= 256 {
		clear(r.locators)
	}
	r.locators[key] = artSource{id, loc}
}

func uniqueName(name, key string, used map[string]bool) string {
	if !used[strings.ToLower(name)] {
		return name
	}
	base := appid.Label(name)
	for n := 6; n <= 24; n += 2 {
		candidate := base + " " + key[1:1+n]
		if !used[strings.ToLower(candidate)] {
			return candidate
		}
	}
	// A user may have chosen even the disambiguation suffix.
	for i := 2; ; i++ {
		candidate := base + " " + strconv.Itoa(i)
		if !used[strings.ToLower(candidate)] {
			return candidate
		}
	}
}

func (r *registry) confirm(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.pending[key]
	if !ok {
		return
	}
	delete(r.pending, key)
	a.Name = uniqueName(a.Name, a.ID, r.used)
	r.used[strings.ToLower(a.Name)] = true
	r.labels[key] = a.Name
	r.confirmed = append(r.confirmed, a)
	select {
	case r.signal <- struct{}{}:
	default:
	}
}

func (r *registry) take() []settings.App {
	r.mu.Lock()
	defer r.mu.Unlock()
	batch := r.confirmed
	r.confirmed = nil
	return batch
}

func (r *registry) config(paused bool) collector.Config {
	return collector.Config{Paused: paused, Resolve: r.resolve, OnFirstUse: r.confirm}
}

func rulesFor(set settings.Settings) activity.Rules {
	rules := activity.Rules{Apps: map[string]activity.Rule{}, Domains: map[string]activity.Rule{}}
	for _, a := range set.Apps {
		rules.Apps[a.StorageKey()] = appRule(set, a)
	}
	return rules
}

// Only the supervisor loop writes preferences. Discovery is metadata,
// never a reason to restart the source. A late batch from the old session
// cannot replace a rule that the user just saved.
func (s *Supervisor) flushDiscoveries() {
	s.mu.Lock()
	r := s.catalog
	if r == nil || !s.settingsReady || s.storageUnsafe || !s.set.Authorized() || s.busyOp != "" {
		s.mu.Unlock()
		return
	}
	batch := r.take()
	if len(batch) == 0 {
		s.mu.Unlock()
		return
	}
	next := s.set.Clone()
	s.mu.Unlock()
	ids, names := map[string]bool{}, map[string]bool{}
	for _, row := range next.Apps {
		ids[row.Key()] = true
		names[strings.ToLower(row.Name)] = true
	}
	var added []settings.App
	for _, a := range batch {
		if ids[a.Key()] {
			continue
		}
		a.Name = uniqueName(a.Name, a.ID, names)
		a.Category = next.Known(a.Category)
		ids[a.Key()] = true
		names[strings.ToLower(a.Name)] = true
		next.Apps = append(next.Apps, a)
		added = append(added, a)
	}
	if len(added) == 0 {
		return
	}
	saved, err := s.save(next)
	if err == nil {
		next = saved
	}
	s.update(func(st *Status) { s.set = next; st.Apps = len(next.Apps) })
	if err != nil {
		s.markUnsaved(false) // a found app is no pause
		return
	}
	s.clearUnsaved()
	if s.prefetch == nil {
		return
	}
	s.mu.Lock()
	canPrefetch := !s.stopReq && s.st.Phase == Recording && s.sess != nil && !s.sess.Paused() && !s.set.Paused && s.set.Authorized() && s.catalog == r
	s.mu.Unlock()
	if !canPrefetch {
		return
	}
	type candidate struct {
		key string
		src artSource
	}
	var queue []candidate
	r.mu.Lock()
	for _, a := range added {
		if !iconAllowed(next, a) {
			continue
		}
		k := a.Key()
		if src, ok := r.locators[k]; ok {
			queue = append(queue, candidate{key: k, src: src})
		}
	}
	r.mu.Unlock()
	for _, c := range queue {
		s.prefetch.enqueue(c.key, c.src)
	}
}
