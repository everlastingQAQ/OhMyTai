package supervisor

import (
	"context"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/ipc"
)

// ---------- days.read ----------

// longPause is the shortest pause, in seconds, that ends a stretch of use.
const longPause = 300

// DaySum is what one local day adds to the statistics. A year holds many of
// them, so both lists are flat numbers. Times are seconds on the day's clock.
type DaySum struct {
	Date string `json:"date"`
	// Runs has three numbers per stretch: start, end and the counted seconds
	// in between.
	Runs []int64 `json:"runs"`
	// Uses has four numbers per target, category and hour: their places in
	// the answer's lists, the hour and its seconds.
	Uses []int64 `json:"uses"`
}

// DaysResult is one days.read answer.
type DaysResult struct {
	ZoneRev  uint64 `json:"zoneRev"`
	DataRev  uint64 `json:"dataRev"` // every day is at least this new
	StoreGen uint64 `json:"storeGen"`
	// From is the earliest day covered. Later requests ask for the days before it.
	From       string              `json:"from"`
	Targets    []SumTarget         `json:"targets"`
	Categories []activity.Category `json:"categories"`
	Days       []DaySum            `json:"days"` // newest first, without unused days
}

// SumTarget is an app or a site of days.read. A site says which app it was
// looked at in: its time belongs to the category that app is in now, and to
// that app's own page. The same site in two browsers is two of these.
type SumTarget struct {
	Kind, Name string
	App        string `json:",omitempty"`
}

// ReadDays sums up the days from first to last, newest first, until its share
// of time is used up; the answer says how far it got. Every day is a gated
// read of its own, so neither a day.read nor a write waits for all of them.
func (s *Supervisor) ReadDays(ctx context.Context, first, last string, zoneRev uint64) (DaysResult, *ipc.Error) {
	from, ok := civil(first)
	to, valid := civil(last)
	if !ok || !valid || from.After(to) {
		return DaysResult{}, ipc.E(ipc.CodeBadDate, false)
	}
	r, e := s.reader(zoneRev)
	if e != nil {
		return DaysResult{}, e
	}
	out := DaysResult{ZoneRev: r.rev, StoreGen: r.gen, Targets: []SumTarget{}, Categories: []activity.Category{}, Days: []DaySum{}}
	places := sumPlaces{out: &out, targets: map[SumTarget]int64{}, categories: map[activity.Category]int64{}}
	var catalog *registry
	x := s.namesIndex()
	enough := time.Now().Add(s.d.T.ReadShare)
	for day := to; !day.Before(from) && (catalog == nil || time.Now().Before(enough)); day = day.AddDate(0, 0, -1) {
		date := day.Format(time.DateOnly)
		d, rev, c, e := r.day(ctx, date)
		if e != nil && e.Retry && catalog != nil {
			break // hand over what there is
		}
		if e != nil && e.Code != ipc.CodeBadDate { // a zone may skip a day
			return DaysResult{}, e
		}
		out.From = date
		if e != nil {
			continue
		}
		if catalog == nil {
			catalog, out.DataRev = c, rev // versions only grow
		}
		x.Fold(&d, c.row)
		if sum := places.sum(d); len(sum.Runs) > 0 {
			out.Days = append(out.Days, sum)
		}
	}
	name(out.Targets, catalog)
	return out, nil
}

// name calls the apps among targets, and those a site was looked at in, what
// people call them.
func name(targets []SumTarget, catalog *registry) {
	var apps []activity.Target
	for _, t := range targets {
		if t.Kind == "app" {
			apps = append(apps, activity.Target{Kind: "app", Name: t.Name})
		} else {
			apps = append(apps, activity.Target{Kind: "app", Name: t.App})
		}
	}
	names := catalog.names(apps)
	for i, t := range targets {
		if called := names[apps[i].Name]; called != "" {
			if t.Kind == "app" {
				targets[i].Name = called
			} else {
				targets[i].App = called
			}
		}
	}
}

func civil(date string) (time.Time, bool) {
	t, err := time.Parse(time.DateOnly, date)
	return t, err == nil && dateRe.MatchString(date)
}

// sumPlaces hands out the places of targets and categories in one answer.
type sumPlaces struct {
	out        *DaysResult
	targets    map[SumTarget]int64
	categories map[activity.Category]int64
}

func place[T comparable](known map[T]int64, list *[]T, v T) int64 {
	i, ok := known[v]
	if !ok {
		i = int64(len(*list))
		known[v] = i
		*list = append(*list, v)
	}
	return i
}

// sum adds up one day. Whole intervals decide what belongs together; each
// second counts in its hour on the clock of the zone segment that holds it,
// as in HourlySeconds.
func (p sumPlaces) sum(d dayview.Day) DaySum {
	r := d.Snapshot.Unified
	out := DaySum{Date: r.Date}
	midnight, _ := time.Parse(time.DateOnly, r.Date)
	type use struct{ target, category, hour int64 }
	places := map[use]int{}
	seg, last := 0, int64(0)
	for i, v := range r.Timeline {
		start, end := v.Start.Unix(), v.End.Unix()
		ranked := d.Targets[d.Keys.Unified[i]]
		target := SumTarget{Kind: ranked.Kind, Name: ranked.Name}
		if ranked.Kind == "site" {
			target.App = v.App
		}
		u := use{target: place(p.targets, &p.out.Targets, target), category: place(p.categories, &p.out.Categories, v.Category)}
		opens, closes := int64(-1), int64(0)
		for at := start; at < end; {
			for seg < len(d.Zone) && d.Zone[seg].End <= at {
				seg++
			}
			if seg == len(d.Zone) {
				break
			}
			z := d.Zone[seg]
			clock := at + int64(z.Offset) - midnight.Unix()
			to := min(end, z.End, at+3600-clock%3600)
			u.hour = clock / 3600
			n, ok := places[u]
			if !ok {
				n = len(out.Uses)
				places[u] = n
				out.Uses = append(out.Uses, u.target, u.category, u.hour, 0)
			}
			out.Uses[n+3] += to - at
			if opens < 0 {
				opens = clock
			}
			closes, at = clock+to-at, to
		}
		if n := len(out.Runs); n > 0 && start-last < longPause {
			out.Runs[n-2] = closes
			out.Runs[n-1] += end - start
		} else {
			out.Runs = append(out.Runs, opens, closes, end-start)
		}
		last = end
	}
	return out
}

// dayReader reads days of one Store generation under one zone rule.
type dayReader struct {
	s     *Supervisor
	gate  *readGate
	store *activity.Store
	gen   uint64
	loc   *time.Location
	rev   uint64
}

func (s *Supervisor) reader(zoneRev uint64) (dayReader, *ipc.Error) {
	s.mu.Lock()
	ph, r := s.st.Phase, dayReader{s: s, gate: s.gate, store: s.store, gen: s.gen}
	s.mu.Unlock()
	if !in(ph, Recording, Paused, SourceRetry, SourceError) || r.gate == nil || r.store == nil {
		return dayReader{}, ipc.Unavailable(ph)
	}
	r.loc, r.rev = s.d.Zone.Current()
	if zoneRev != r.rev {
		return dayReader{}, ipc.E(ipc.CodeZoneStale, false)
	}
	return r, nil
}

// day is one read through the gate. It fails once the rule or the generation
// has moved on; else the catalog still belongs to what was read.
func (r dayReader) day(ctx context.Context, date string) (dayview.Day, uint64, *registry, *ipc.Error) {
	s := r.s
	fail := func(e *ipc.Error) (dayview.Day, uint64, *registry, *ipc.Error) { return dayview.Day{}, 0, nil, e }
	type pair struct {
		d dayview.Day
		v uint64
	}
	out, err := r.gate.read(ctx, func(c context.Context) (any, error) {
		d, v, err := s.d.ReadDay(c, r.store, date, r.loc)
		return pair{d, v}, err
	})
	if err != nil {
		return fail(s.readError(err))
	}
	if _, now := s.d.Zone.Current(); now != r.rev {
		return fail(ipc.E(ipc.CodeZoneStale, false))
	}
	s.mu.Lock()
	ph, catalog := s.st.Phase, s.catalog
	current := s.gate == r.gate && s.gen == r.gen && in(ph, Recording, Paused, SourceRetry, SourceError)
	s.mu.Unlock()
	if !current {
		return fail(ipc.Unavailable(ph))
	}
	p := out.(pair)
	if len(p.d.Snapshot.Unified.Timeline) > 0 {
		s.noteEarliest(r.gen, p.d.Snapshot.Unified.Timeline[0].Start)
	}
	return p.d, p.v, catalog, nil
}
