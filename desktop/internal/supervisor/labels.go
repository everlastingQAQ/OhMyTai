package supervisor

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/lang"
)

// nameBytes is the most a name may take, as the store and the pages have it.
const nameBytes = 96

func (r *registry) relabel(d *dayview.Day) { r.relabelIn(d, r.tongue()) }

// Present aliases at the V2 boundary, with the names made up here in l.
// Seconds, historical categories and SQLite rows are untouched. Rebuild tie
// order and the corresponding timeline indices together so that a rename
// cannot corrupt the snapshot.
func (r *registry) relabelIn(d *dayview.Day, l lang.Lang) {
	names := r.namesIn(d.Targets, l)
	if len(names) == 0 {
		return
	}
	compare := func(a, b activity.Target) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
	}
	rename := func(t *activity.Target) {
		if t.Kind == "app" {
			t.Name = cmp.Or(names[t.Name], t.Name)
		}
	}
	for i := range d.Targets {
		rename(&d.Targets[i])
	}
	before := slices.Clone(d.Targets)
	slices.SortFunc(d.Targets, compare)
	index := make(map[activity.Target]int, len(d.Targets))
	for i, t := range d.Targets {
		index[t] = i
	}
	for _, keys := range [][]int{d.Keys.Apps, d.Keys.Unified} {
		for i, k := range keys {
			keys[i] = index[before[k]]
		}
	}
	for _, rows := range [][]activity.Usage{d.Snapshot.AppsRanking, d.Snapshot.Unified.Ranking} {
		for i := range rows {
			rename(&rows[i].Target)
		}
		slices.SortFunc(rows, func(a, b activity.Usage) int {
			return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), compare(a.Target, b.Target))
		})
	}
	for i := range d.Snapshot.Unified.Timeline {
		p := &d.Snapshot.Unified.Timeline[i]
		p.App = cmp.Or(names[p.App], p.App)
	}
}

// row reports whether a stored name is that of an app in the settings.
func (r *registry) row(key string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.labels[key] != ""
}

// orphan keeps readable an identity whose row was never saved.
func orphan(key string, l lang.Lang) string {
	if len(key) == 37 && strings.HasPrefix(key, "OMT-") && strings.ContainsRune("pvxcd", rune(key[4])) &&
		strings.Trim(key[5:], "0123456789abcdef") == "" {
		return unnamed.In(l) + " " + key[5:11]
	}
	return key
}

// stem is a name without what may have been put after it, and how often.
func stem(name, past string) (string, int) {
	n := 0
	for strings.HasSuffix(name, past) {
		name, n = strings.TrimSuffix(name, past), n+1
	}
	return strings.ToLower(name), n
}

// tongue is the language the names made up here are in.
func (r *registry) tongue() lang.Lang {
	if r != nil && r.language != nil {
		return r.language()
	}
	return lang.ZH
}

// names maps the stored app names among targets to what people call them,
// where that differs. An old app never takes the name of a current one, used
// among these targets or not.
//
// What a key is called follows from the key and the settings alone, so that a
// day, a long period, the CSV and the list of all apps agree, and two keys are
// never called the same: whatever gives way to a current name gets as many
// suffixes as tell it from every current name, the same number for all that
// differ only in that, or by case.
func (r *registry) names(targets []activity.Target) map[string]string {
	return r.namesIn(targets, r.tongue())
}

// namesIn is names with what is made up here in l.
func (r *registry) namesIn(targets []activity.Target, l lang.Lang) map[string]string {
	if r == nil || len(targets) == 0 {
		return nil
	}
	past := oldSuffix.In(l)
	names := make(map[string]string)
	var historical []string
	times := make(map[string]int)
	r.mu.Lock()
	for _, label := range r.labels {
		base, n := stem(label, past)
		times[base] = max(times[base], n+1)
	}
	for _, t := range targets {
		if t.Kind != "app" {
			continue
		}
		if label := r.labels[t.Name]; label != "" {
			if label != t.Name {
				names[t.Name] = label
			}
		} else {
			historical = append(historical, t.Name)
		}
	}
	r.mu.Unlock()
	// A v1 user could remove a row and reuse its name. Keep both targets
	// distinct, with the current user's name taking precedence. If power
	// failed between a durable first use and saving the catalog, keep the
	// orphan readable until the same identity is seen again.
	for _, old := range historical {
		label := orphan(old, l)
		base, _ := stem(label, past)
		if n := times[base]; n > 0 {
			suffix := strings.Repeat(past, n)
			// A name has its bound, with what is put after it.
			for len(label)+len(suffix) > nameBytes {
				_, size := utf8.DecodeLastRuneInString(label)
				label = strings.TrimSpace(label[:len(label)-size])
			}
			label += suffix
		}
		if label != old {
			names[old] = label
		}
	}
	return names
}
