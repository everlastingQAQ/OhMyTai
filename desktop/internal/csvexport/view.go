package csvexport

import (
	"strings"

	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/settings"
)

// Categories names the category time counts under as the views do: the one the
// app is in now, for all of its time; for an app not in the list, the one the
// time was stored with, if the user still has it. The names are in l.
func Categories(set settings.Settings, l lang.Lang) func(app, stored string) string {
	names := map[string]string{}
	words := map[string]string{} // days store the five in small letters
	for _, c := range set.Categories {
		names[c.ID] = set.CategoryName(c, l)
		words[strings.ToLower(c.ID)] = c.ID
	}
	now := map[string]string{}
	for _, a := range set.Apps {
		now[appKey(a.Name)] = a.Category
	}
	return func(app, stored string) string {
		id, known := now[appKey(app)]
		if !known {
			id = words[stored]
		}
		if name, ok := names[id]; ok {
			return name
		}
		return none.In(l)
	}
}

func appKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// FromView is a day of the statistics views as a day to export. The intervals
// are the counted ones, so idle time taken off is not among them, and they are
// cut at midnight. The totals are the views' own ranking by app.
func FromView(d dayview.Day, category func(app, stored string) string, l lang.Lang) Day {
	out := Day{Date: d.Snapshot.Unified.Date}
	for _, z := range d.Zone {
		out.Offsets = append(out.Offsets, z.Offset)
	}
	spent := map[string]map[string]int64{} // by app and category
	sites := map[string]map[string]int64{} // by app and site
	add := func(to map[string]map[string]int64, app, key string, seconds int64) {
		if to[app] == nil {
			to[app] = map[string]int64{}
		}
		to[app][key] += seconds
	}
	for _, v := range d.Snapshot.Unified.Timeline {
		c := category(v.App, string(v.Category))
		out.Intervals = append(out.Intervals, Interval{Start: v.Start, End: v.End, App: v.App, Category: c, Site: v.Domain})
		add(spent, v.App, c, v.End.Unix()-v.Start.Unix())
		if v.Domain != "" {
			add(sites, v.App, v.Domain, v.End.Unix()-v.Start.Unix())
		}
	}
	for _, u := range d.Snapshot.AppsRanking {
		// An app not in the list may have time under two: the larger names it.
		best := none.In(l)
		var most int64
		for c, n := range spent[u.Name] {
			if n > most || n == most && c < best {
				best, most = c, n
			}
		}
		// The app's sites, and what is left of its total without one.
		rest := u.Seconds
		for site, n := range sites[u.Name] {
			out.Totals = append(out.Totals, Total{App: u.Name, Category: best, Site: site, Seconds: n})
			rest -= n
		}
		if rest > 0 || len(sites[u.Name]) == 0 {
			out.Totals = append(out.Totals, Total{App: u.Name, Category: best, Seconds: rest})
		}
	}
	return out
}
