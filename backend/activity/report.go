package activity

import (
	"context"
	"errors"
	"time"

	"ohmytai/backend/activity/internal/daily"
)

type View uint8

const (
	Unified  View = View(daily.Unified) // Attribute known sites to their domain, everything else to its app.
	AppsOnly View = View(daily.AppsOnly)
)

var ErrView = errors.New("activity: invalid ranking view")

type Report struct {
	Date            string
	TotalSeconds    int64
	HourlySeconds   [24]int64
	CategorySeconds map[Category]int64
	Timeline        []Interval
	Ranking         []Usage
}

type Interval struct {
	Start, End  time.Time
	App, Domain string
	Category    Category
}

// Target is either an app or a site. A site used from multiple browsers has
// one entry in the unified ranking.
type Target struct {
	Kind string // "app" or "site"
	Name string
}

type Usage struct {
	Target
	Seconds int64
}

// Day reports the local calendar day containing date in date.Location().
// All aggregates derive from the same clipped, de-duplicated intervals.
func (s *Store) Day(ctx context.Context, date time.Time, view View) (Report, error) {
	if !daily.View(view).Valid() {
		return Report{}, ErrView
	}
	day, err := daily.Load(ctx, s.db, date, daily.DefaultIdle)
	if err != nil {
		return Report{}, publicError(err)
	}
	ranking, err := day.Ranking(daily.View(view))
	if err != nil {
		return Report{}, publicError(err)
	}
	report := publicReport(day.Summary(), ranking)
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	return report, nil
}

// DaySnapshot combines the unified report, application ranking and anonymous
// details from a single read. It contains identifying data.
type DaySnapshot struct {
	Unified     Report
	AppsRanking []Usage
	Details     []Detail
}

// ReadDay resolves a local date once for all three views. Use DayDetails
// when the caller should receive anonymous reasons only.
func (s *Store) ReadDay(ctx context.Context, date time.Time) (DaySnapshot, error) {
	return readDay(ctx, s.db, date)
}

// ReadDayVersioned binds the snapshot to its in-process data version without
// changing DaySnapshot's public representation or the V2 JSON payload.
// As with the other day reads, cancellation does not interrupt an admitted
// SQLite query. A canceled result is discarded after computation. The caller
// must check its own deadline again when using an asynchronously delivered result.
func (s *Store) ReadDayVersioned(ctx context.Context, date time.Time) (DaySnapshot, uint64, error) {
	r := &versionedReader{g: s.gate}
	d, err := readDay(ctx, r, date)
	if err != nil {
		return DaySnapshot{}, 0, err
	}
	return d, r.version, nil
}

func readDay(ctx context.Context, r daily.Reader, date time.Time) (DaySnapshot, error) {
	day, err := daily.Load(ctx, r, date, daily.DefaultIdle)
	if err != nil {
		return DaySnapshot{}, publicError(err)
	}
	unified, err := day.Ranking(daily.Unified)
	if err != nil {
		return DaySnapshot{}, publicError(err)
	}
	apps, err := day.Ranking(daily.AppsOnly)
	if err != nil {
		return DaySnapshot{}, publicError(err)
	}
	snapshot := DaySnapshot{
		Unified:     publicReport(day.Summary(), unified),
		AppsRanking: publicRanking(apps),
		Details:     publicDetails(day.Details()),
	}
	if err := ctx.Err(); err != nil {
		return DaySnapshot{}, err
	}
	return snapshot, nil
}

// Keep the named public types in activity, including map keys and slice elements.
func publicReport(r daily.Summary, ranking []daily.Usage) Report {
	out := Report{
		Date:            r.Date,
		TotalSeconds:    r.TotalSeconds,
		HourlySeconds:   r.HourlySeconds,
		CategorySeconds: make(map[Category]int64, len(r.CategorySeconds)),
		Timeline:        make([]Interval, len(r.Timeline)),
		Ranking:         publicRanking(ranking),
	}
	for key, seconds := range r.CategorySeconds {
		out.CategorySeconds[Category(key)] = seconds
	}
	for i, v := range r.Timeline {
		out.Timeline[i] = Interval{Start: v.Start, End: v.End, App: v.App, Domain: v.Domain, Category: Category(v.Category)}
	}
	return out
}

func publicRanking(ranking []daily.Usage) []Usage {
	out := make([]Usage, len(ranking))
	for i, v := range ranking {
		out[i] = Usage{Target: Target(v.Target), Seconds: v.Seconds}
	}
	return out
}
