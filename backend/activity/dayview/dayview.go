// Package dayview adds ranking keys and local clock segments to one activity
// snapshot. A Day contains identifying data and is intended for a trusted UI.
package dayview

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/internal/daily"
)

// Day is the version 2 JSON payload. Targets is the tie order for both
// rankings, independent of usage. Indices are local to this result.
type Day struct {
	Version  int
	Snapshot activity.DaySnapshot
	Targets  []activity.Target
	Keys     Keys
	Zone     []Segment
}

// Keys associates each counted Timeline interval with its target indices.
// Anonymous Details have different boundaries and carry no keys.
type Keys struct {
	Unified []int
	Apps    []int
}

// Segment covers Unix seconds [Start, End) at Offset seconds east of UTC.
// Touching segments with equal offsets are merged even if the zone name
// changes. HourlySeconds counts each second in its local hour at that offset.
// Adjacent segments may share a Timeline interval. A gap belongs to another day.
type Segment struct {
	Start, End int64
	Offset     int
}

// ErrDate indicates an invalid date, missing location, skipped day or a
// clock that cannot be represented losslessly by standard Go JSON timestamps.
var ErrDate = errors.New("dayview: invalid or unsupported local date")

// Today returns the local YYYY-MM-DD for now. Use the same location for
// ReadDay. A host that changes time zone rules must invalidate its own cache.
func Today(now time.Time, loc *time.Location) (string, error) {
	if loc == nil {
		return "", ErrDate
	}
	date := now.In(loc).Format(time.DateOnly)
	if _, err := segments(date, loc); err != nil {
		return "", err
	}
	return date, nil
}

// ReadDay resolves the requested YYYY-MM-DD before reading the store once.
// A valid empty day still has clock segments and unobserved details.
func ReadDay(ctx context.Context, store *activity.Store, date string, loc *time.Location) (Day, error) {
	return readDay(ctx, store, date, loc, nil)
}

// ReadDayVersioned returns the store version separately from wire version 2.
func ReadDayVersioned(ctx context.Context, store *activity.Store, date string, loc *time.Location) (Day, uint64, error) {
	var version uint64
	d, err := readDay(ctx, store, date, loc, &version)
	if err != nil {
		return Day{}, 0, err
	}
	return d, version, nil
}
func readDay(ctx context.Context, store *activity.Store, date string, loc *time.Location, version *uint64) (Day, error) {
	if err := ctx.Err(); err != nil {
		return Day{}, err
	}
	zone, err := segments(date, loc)
	if err != nil {
		return Day{}, err
	}
	if store == nil {
		return Day{}, activity.ErrStorage
	}
	// The first real instant may be after midnight. Constructing a local
	// midnight directly can silently select an adjacent date.
	first := time.Unix(zone[0].Start, 0).In(loc)
	var snapshot activity.DaySnapshot
	if version != nil {
		snapshot, *version, err = store.ReadDayVersioned(ctx, first)
	} else {
		snapshot, err = store.ReadDay(ctx, first)
	}
	if err != nil {
		return Day{}, err
	}
	targets, keys := rankingKeys(snapshot)
	if err := ctx.Err(); err != nil {
		return Day{}, err
	}
	return Day{Version: 2, Snapshot: snapshot, Targets: targets, Keys: keys, Zone: zone}, nil
}

func segments(date string, loc *time.Location) ([]Segment, error) {
	wall, err := time.Parse(time.DateOnly, date)
	if err != nil || loc == nil {
		return nil, ErrDate
	}
	windows := daily.DayWindows(wall, loc)
	if len(windows) == 0 {
		return nil, ErrDate
	}
	zone := make([]Segment, len(windows))
	for i, w := range windows {
		// RFC3339 stores whole minutes only. Check each exclusive end in
		// its actual zone, including transitions just outside the date.
		end := time.Unix(w.End, 0).In(loc)
		_, offset := end.Zone()
		if !validOffset(w.Offset) || !validOffset(offset) || end.Year() < 0 || end.Year() > 9999 {
			return nil, ErrDate
		}
		zone[i] = Segment{Start: w.Start, End: w.End, Offset: w.Offset}
	}
	return zone, nil
}

func validOffset(offset int) bool {
	return offset%60 == 0 && offset > -24*3600 && offset < 24*3600
}

func rankingKeys(snapshot activity.DaySnapshot) ([]activity.Target, Keys) {
	index := make(map[daily.Target]int)
	for _, rank := range [][]activity.Usage{snapshot.Unified.Ranking, snapshot.AppsRanking} {
		for _, row := range rank {
			index[daily.Target(row.Target)] = 0
		}
	}
	targets := make([]activity.Target, len(index))
	for i, target := range slices.SortedFunc(maps.Keys(index), daily.CompareTarget) {
		targets[i] = activity.Target(target)
		index[target] = i
	}
	timeline := snapshot.Unified.Timeline
	keys := Keys{Unified: make([]int, len(timeline)), Apps: make([]int, len(timeline))}
	for i, p := range timeline {
		keys.Unified[i] = index[daily.TargetOf(p.App, p.Domain, daily.Unified)]
		keys.Apps[i] = index[daily.TargetOf(p.App, p.Domain, daily.AppsOnly)]
	}
	return targets, keys
}
