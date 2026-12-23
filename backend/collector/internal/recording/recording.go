// Package recording is the only adapter between observations and activity.
package recording

import (
	"context"
	"errors"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/timeline"
	"ohmytai/backend/collector/observe"
)

type Policy interface {
	ForegroundPolicy(app, domain string) (activity.Policy, bool, error)
}

// Filter also guards custom sources. Never salvage the app if a site rule
// might be bypassed, or pass an unapproved string on to the writer.
func Filter(r Policy, s observe.Sample, paused, reset bool) timeline.Point {
	p := timeline.Point{Sample: s, Paused: paused, Reset: reset}
	p.App, p.Domain, p.Video = "", "", false
	if paused || s.Locked || s.Sleeping || s.Invalid {
		return p
	}
	// Privacy evidence cannot be cancelled by an inconsistent browser bit.
	// Only ordinary browser windows may supply site data.
	switch s.Mode {
	case observe.Ordinary:
		if !s.Browser {
			return p
		}
	case observe.Unverified:
		if s.Domain != "" {
			return p
		}
	default: // Private and unknown future values
		return p
	}
	rule, restricted, err := r.ForegroundPolicy(s.App, "")
	if err != nil {
		return p
	}
	if rule == activity.Exclude {
		p.App = s.App
		p.Excluded = true
		return p
	}
	if s.Browser {
		if s.Mode == observe.Ordinary && s.Domain != "" {
			site, _, err := r.ForegroundPolicy(s.App, s.Domain)
			if err != nil {
				return p
			}
			p.Domain = s.Domain
			rule = site
		}
		if p.Domain == "" && restricted {
			return p
		}
	}
	p.App = s.App
	p.Excluded = rule == activity.Exclude
	p.Video = rule == activity.Standard && s.Video
	return p
}

type History interface {
	DayDetails(context.Context, time.Time) ([]activity.Detail, error)
}
type Change struct {
	Start, End  time.Time
	DataVersion uint64
}

var ErrWrite = errors.New("collector: local timeline unavailable")

// Batcher has a single owner. A failed high-water read leaves the next
// second and all batching state intact. A prior day is flushed separately.
type Batcher struct {
	day, through time.Time
	batch        Batch
	resumeIdle   bool
}

type Batch []activity.Event

func (b Batch) Change(version uint64) Change {
	return Change{Start: b[0].Start.Add(-activity.IdleLimit), End: b[len(b)-1].End.Add(activity.IdleLimit), DataVersion: version}
}

func (w *Batcher) Before(s timeline.Span) bool {
	return len(w.batch) != 0 && time.Unix(s.Start, 0).UTC().Truncate(24*time.Hour) != w.day
}

func (w *Batcher) Due() bool {
	return len(w.batch) > 0 && (len(w.batch) >= 15 || w.through.Sub(w.batch[0].Start) >= 15*time.Second)
}

func (w *Batcher) Freeze() Batch {
	b := w.batch
	w.batch = nil
	return b
}

// beginDay checks history before accepting the first group of a UTC day.
// The previous day is needed only for a restart at exactly midnight.
func (w *Batcher) beginDay(ctx context.Context, store History, start, day time.Time, startup bool) error {
	ds, err := store.DayDetails(ctx, day)
	if err != nil {
		return err
	}
	if w.day.IsZero() && startup {
		prior := ds
		if start == day {
			prior, err = store.DayDetails(ctx, day.Add(-time.Second))
			if err != nil {
				return err
			}
		}
		for _, d := range prior {
			if d.End.Equal(start) && d.Reason.ContinuesIdle() {
				w.resumeIdle = true
			}
		}
	}
	for _, d := range ds {
		if d.Reason != activity.ReasonUnobserved && d.End.After(w.through) {
			w.through = d.End
		}
	}
	w.day = day
	return nil
}

// Admit returns true for a high-water skip. A group is exactly
// one UTC second, so neither a day change nor a batch limit can split it.
func (w *Batcher) Admit(ctx context.Context, store History, s timeline.Span) (bool, error) {
	if s.End != s.Start+1 || w.Before(s) {
		return false, activity.ErrEvent
	}
	start, end := time.Unix(s.Start, 0).UTC(), time.Unix(s.End, 0).UTC()
	day := start.Truncate(24 * time.Hour)
	if day != w.day {
		startup := len(s.Candidates) > 0 && s.Candidates[0].State == timeline.StartupIdle
		if err := w.beginDay(ctx, store, start, day, startup); err != nil {
			return false, err
		}
	}
	if start.Before(w.through) {
		w.resumeIdle = false
		return true, nil
	}
	w.appendGroup(start, end, s)
	w.through = end
	return false, nil
}

func (w *Batcher) appendGroup(start, end time.Time, s timeline.Span) {
	first := len(w.batch)
	add := func(state activity.State, app, domain string) {
		w.batch = append(w.batch, activity.Event{Start: start, End: end, State: state, App: app, Domain: domain})
	}
	states := [...]activity.State{timeline.Active: activity.Active, timeline.Idle: activity.Idle,
		timeline.Video: activity.ForegroundVideo, timeline.StartupIdle: activity.Idle}
	for _, v := range s.Candidates {
		if v.State == timeline.StartupIdle && !w.resumeIdle {
			continue
		}
		add(states[v.State], v.App, v.Domain)
	}
	if v := s.Exclusion; v.App != "" {
		add(activity.Idle, v.App, v.Domain)
	}
	if s.Paused {
		add(activity.Paused, "", "")
	}
	if s.Locked {
		add(activity.Locked, "", "")
	}
	if s.Sleeping {
		add(activity.Sleeping, "", "")
	}
	if s.Unknown || len(w.batch) == first {
		add(activity.Unknown, "", "")
	}
	// Keep every competing observation in the same Record call. Coalescing
	// a single touching observation does not change the winner at any second.
	if first > 0 && len(w.batch) == first+1 {
		a, b := &w.batch[first-1], w.batch[first]
		if a.End == start && a.State == b.State && a.App == b.App && a.Domain == b.Domain {
			a.End = end
			w.batch[first] = activity.Event{}
			w.batch = w.batch[:first]
		}
	}
}
