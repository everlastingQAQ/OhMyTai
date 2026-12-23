package supervisor

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/appid"
)

// Present aliases at the V2 boundary. Seconds, historical categories and
// SQLite rows are untouched. Rebuild tie order and the corresponding
// timeline indices together so that a rename cannot corrupt the snapshot.
func (r *registry) relabel(d *dayview.Day) {
	names := r.names(d.Targets, false)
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

// names maps the stored app names among targets to what people call them,
// where that differs. An old app never takes the name of a current one: of
// one among the targets, or of any with `whole`, so that the parts of a long
// period agree.
func (r *registry) names(targets []activity.Target, whole bool) map[string]string {
	if r == nil || len(targets) == 0 {
		return nil
	}
	names := make(map[string]string)
	var historical []string
	used := make(map[string]bool)
	r.mu.Lock()
	if whole {
		for _, label := range r.labels {
			used[strings.ToLower(label)] = true
		}
	}
	for _, t := range targets {
		if t.Kind != "app" {
			continue
		}
		if label := r.labels[t.Name]; label != "" {
			used[strings.ToLower(label)] = true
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
		label := old
		if len(old) == 37 && strings.HasPrefix(old, "OMT-") && strings.ContainsRune("pvxcd", rune(old[4])) &&
			strings.Trim(old[5:], "0123456789abcdef") == "" {
			label = "未命名应用 " + old[5:11]
		}
		if used[strings.ToLower(label)] {
			base := appid.Label(label) + " 历史"
			label = base
			for n := 2; used[strings.ToLower(label)]; n++ {
				label = base + " " + strconv.Itoa(n)
			}
		}
		used[strings.ToLower(label)] = true
		if label != old {
			names[old] = label
		}
	}
	return names
}
