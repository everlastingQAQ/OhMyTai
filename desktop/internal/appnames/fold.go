package appnames

import (
	"cmp"
	"slices"
	"strings"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
)

// Fold makes a day as it was read, under the stored keys, into the day of the
// apps the user knows: merged names count under their head, and an app without
// a row has the category the file gives it. row tells whether a key has a row
// in the settings; the category of such an app is applied where it is shown.
//
// Times are untouched: the same seconds are counted, under other names.
func (x Index) Fold(d *dayview.Day, row func(key string) bool) {
	if x.doc.Empty() {
		return
	}
	target := func(t activity.Target) activity.Target {
		if t.Kind == "app" {
			t.Name = x.Head(t.Name)
		}
		return t
	}
	type keyed struct{ unified, apps activity.Target }
	report := &d.Snapshot.Unified
	timeline, keys := report.Timeline[:0:0], []keyed{}
	categories := map[activity.Category]int64{}
	for i, v := range report.Timeline {
		k := keyed{target(d.Targets[d.Keys.Unified[i]]), target(d.Targets[d.Keys.Apps[i]])}
		v.App = x.Head(v.App)
		// For all of its time, a website's too, as with the category of a row.
		if category := x.Category(v.App); category != "" && !row(v.App) {
			v.Category = activity.Category(strings.ToLower(category))
		}
		categories[v.Category] += v.End.Unix() - v.Start.Unix()
		if n := len(timeline); n > 0 {
			last := &timeline[n-1]
			if last.End.Equal(v.Start) && last.App == v.App && last.Domain == v.Domain && last.Category == v.Category {
				last.End = v.End
				continue
			}
		}
		timeline, keys = append(timeline, v), append(keys, k)
	}
	report.Timeline, report.CategorySeconds = timeline, categories

	compare := func(a, b activity.Target) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
	}
	ranking := func(rows []activity.Usage) []activity.Usage {
		sum := map[activity.Target]int64{}
		for _, u := range rows {
			sum[target(u.Target)] += u.Seconds
		}
		out := make([]activity.Usage, 0, len(sum))
		for t, seconds := range sum {
			out = append(out, activity.Usage{Target: t, Seconds: seconds})
		}
		slices.SortFunc(out, func(a, b activity.Usage) int {
			return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), compare(a.Target, b.Target))
		})
		return out
	}
	report.Ranking, d.Snapshot.AppsRanking = ranking(report.Ranking), ranking(d.Snapshot.AppsRanking)

	d.Targets = d.Targets[:0:0]
	for _, rows := range [][]activity.Usage{report.Ranking, d.Snapshot.AppsRanking} {
		for _, u := range rows {
			d.Targets = append(d.Targets, u.Target)
		}
	}
	slices.SortFunc(d.Targets, compare)
	d.Targets = slices.Compact(d.Targets)
	at := func(t activity.Target) int {
		i, _ := slices.BinarySearchFunc(d.Targets, t, compare)
		return i
	}
	d.Keys = dayview.Keys{Unified: make([]int, len(keys)), Apps: make([]int, len(keys))}
	for i, k := range keys {
		d.Keys.Unified[i], d.Keys.Apps[i] = at(k.unified), at(k.apps)
	}
}
