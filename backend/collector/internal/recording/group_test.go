package recording

import (
	"context"
	"fmt"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/timeline"
	"ohmytai/backend/collector/observe"
)

type batches struct {
	flaky
	commits [][]activity.Event
}

func TestTwoClosedGroupsStraddleBatchLimitAndMidnight(t *testing.T) {
	var db batches
	w := Writer{Store: &db}
	// One remaining slot in the nominal batch. The first closed group
	// competes for 23:59:59, the second contains only the steady video.
	for i := int64(86385); i < 86399; i++ {
		g := timeline.Span{Start: i, End: i + 1, Candidates: []timeline.Candidate{{State: timeline.Video, App: fmt.Sprint(i)}}}
		if err := w.Add(t.Context(), g); err != nil {
			t.Fatal(err)
		}
	}
	var c timeline.Clock
	point := func(ms int64, app string, video bool) timeline.Point {
		return timeline.Point{Sample: observe.Sample{
			At: time.UnixMilli(86399000 + ms), Tick: uint64(10000 + ms),
			Input: uint32(10000 + min(ms, 100)), App: app, Video: video,
		}}
	}
	c.Push(point(-1, "A", false))
	c.Push(point(100, "A", false))
	c.Push(point(999, "B", true))
	groups := c.Push(point(2000, "B", true))
	if len(groups) != 2 {
		t.Fatal("missing group", groups)
	}
	for _, g := range groups {
		if err := w.Add(t.Context(), g); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(db.commits) != 2 || len(db.commits[0]) != 16 || len(db.commits[1]) != 1 {
		t.Fatal("split or lost votes", db.commits)
	}
	a, b, next := db.commits[0][14], db.commits[0][15], db.commits[1][0]
	if a.State != activity.Active || a.App != "A" || b.State != activity.ForegroundVideo || b.App != "B" ||
		a.Start.Unix() != 86399 || a.End.Unix() != 86400 || a.Start != b.Start || a.End != b.End ||
		next.App != "B" || next.State != activity.ForegroundVideo || next.Start != b.End || next.End.Unix() != 86401 {
		t.Fatal(a, b, next)
	}
}

func (b *batches) Record(_ context.Context, events ...activity.Event) error {
	b.commits = append(b.commits, append([]activity.Event(nil), events...))
	return nil
}

func TestAtomicThresholdAndOverflow(t *testing.T) {
	for _, n := range []int{timeline.MaxCandidates, timeline.MaxCandidates + 1} {
		var db batches
		w := Writer{Store: &db}
		at := time.Unix(86399, 0)
		var c timeline.Clock
		for i := -14; i < 0; i++ {
			p := timeline.Point{Sample: observe.Sample{At: at.Add(time.Duration(i) * time.Second), Tick: uint64(20000 + i*1000), App: fmt.Sprint(i), Video: true}}
			for _, g := range c.Push(p) {
				if err := w.Add(t.Context(), g); err != nil {
					t.Fatal(err)
				}
			}
		}
		for i := 0; i < n; i++ {
			p := timeline.Point{Sample: observe.Sample{At: at.Add(time.Duration(i) * time.Millisecond), Tick: uint64(20000 + i), App: fmt.Sprint(i), Video: true}}
			for _, g := range c.Push(p) {
				if err := w.Add(t.Context(), g); err != nil {
					t.Fatal(err)
				}
			}
			c.Push(p) // duplicates must not consume the distinct-candidate budget
		}
		g := c.Push(timeline.Point{Sample: observe.Sample{At: at.Add(time.Second), Tick: 21000}})
		if len(g) != 1 {
			t.Fatal("lost group")
		}
		if len(db.commits) != 0 {
			t.Fatal("premature flush")
		}
		if err := w.Add(t.Context(), g[0]); err != nil {
			t.Fatal(err)
		}
		if len(db.commits) != 1 {
			t.Fatal("split group")
		}
		last := db.commits[0][14:]
		if n == timeline.MaxCandidates {
			if len(last) != n {
				t.Fatal("not all candidates reached the same transaction")
			}
			for _, e := range last {
				if !e.Start.Equal(at) || !e.End.Equal(at.Add(time.Second)) {
					t.Fatal("incorrect interval")
				}
			}
		} else if len(last) != 1 || last[0].State != activity.Unknown || last[0].App != "" || last[0].Domain != "" {
			t.Fatal("overflow must be anonymous")
		}
	}
}
