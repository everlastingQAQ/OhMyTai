package record

import (
	"reflect"
	"slices"
	"testing"

	"ohmytai/backend/activity/internal/span"
)

func TestPlanAcrossWinnersAndReplay(t *testing.T) {
	active := func(start, end int64) span.Span {
		return must(span.Foreground(span.Range{Start: start, End: end}, span.Active, span.Identity{App: "Editor", Category: span.Work}))
	}
	lock := func(start, end int64) span.Span {
		return must(span.Stopped(span.Range{Start: start, End: end}, span.Locked))
	}
	pause := must(span.Stopped(span.Range{Start: 100, End: 110}, span.Paused))
	old := []span.Span{active(0, 100), pause, active(110, 140)}
	original := slices.Clone(old)
	want := Change{
		Remove: []span.Range{{Start: 0, End: 100}, {Start: 110, End: 140}},
		Put:    []span.Span{active(0, 20), lock(20, 100), lock(110, 120), active(120, 140)},
	}
	if got, err := Plan(old, []span.Span{lock(20, 120)}); err != nil || !reflect.DeepEqual(got, want) || !slices.Equal(old, original) {
		t.Fatalf("unexpected edits: %+v", got)
	}
	winners := []span.Span{lock(20, 100), pause, lock(110, 120)}
	if got, err := Plan(winners, []span.Span{lock(20, 120)}); err != nil || !reflect.DeepEqual(got, Change{}) {
		t.Fatal("replay changed rows")
	}
	if got, err := Plan(winners, []span.Span{active(10, 130)}); err != nil || !reflect.DeepEqual(got, Change{Put: []span.Span{active(10, 20), active(120, 130)}}) {
		t.Fatal("late activity overwrote stop")
	}
}

func must(v span.Span, err error) span.Span {
	if err != nil {
		panic(err)
	}
	return v
}

func priorityFixtures(r span.Range) []span.Span {
	return []span.Span{
		must(span.Stopped(r, span.Paused)),
		must(span.Stopped(r, span.Excluded)),
		must(span.Stopped(r, span.Sleeping)),
		must(span.Stopped(r, span.Locked)),
		must(span.Stopped(r, span.Unknown)),
		must(span.Stopped(r, span.LegacyStop)),
		must(span.Foreground(r, span.Active, span.Identity{App: "A", Domain: "a.example", Category: span.Study})),
		must(span.Foreground(r, span.Active, span.Identity{App: "A", Domain: "a.example", Category: span.Work})),
		must(span.Foreground(r, span.Active, span.Identity{App: "A", Domain: "longer.example", Category: span.Work})),
		must(span.Foreground(r, span.Active, span.Identity{App: "B", Domain: "a.example", Category: span.Work})),
		must(span.Foreground(r, span.Active, span.Identity{App: "A", Category: span.Study})),
		must(span.Foreground(r, span.Video, span.Identity{App: "A", Domain: "a.example", Category: span.Study})),
		must(span.Foreground(r, span.Idle, span.Identity{App: "A", Category: span.Study})),
		must(span.Background(r)),
	}
}

func TestPriorityAndTieBreaks(t *testing.T) {
	want := priorityFixtures(span.Range{Start: 0, End: 10})
	batch := slices.Clone(want)
	slices.Reverse(batch)
	slices.SortFunc(batch, compare)
	if !slices.Equal(batch, want) {
		t.Fatalf("priority changed: %+v", batch)
	}
	for _, cause := range span.StopCauses() {
		if !slices.ContainsFunc(want, func(v span.Span) bool { return v.Cause() == cause }) {
			t.Errorf("no priority expectation for cause %d", cause)
		}
	}
	for i, old := range want {
		for j, candidate := range want {
			var expected Change
			if j < i {
				expected = Change{Remove: []span.Range{old.Range()}, Put: []span.Span{candidate}}
			}
			got, err := Plan([]span.Span{old}, []span.Span{candidate})
			if err != nil || !reflect.DeepEqual(got, expected) {
				t.Fatalf("priority old=%d candidate=%d: %+v %v", i, j, got, err)
			}
		}
	}
}

func TestPlanKeepsSourcesAndRejectsInvalidRows(t *testing.T) {
	a := must(span.Background(span.Range{Start: 0, End: 86400}))
	b := must(span.Background(span.Range{Start: 86400, End: 172800}))
	crossing := must(span.Background(span.Range{Start: 86390, End: 86410}))
	input := []span.Span{b, a, crossing, a}
	original := slices.Clone(input)
	c, err := Plan(nil, input)
	if err != nil || !slices.Equal(input, original) {
		t.Fatal("input modified or rejected")
	}
	var cursor int64
	for _, v := range c.Put {
		r := v.Range()
		if r.Start != cursor || r.End-r.Start > 86400 {
			t.Fatal("merged across source bounds or left a gap")
		}
		cursor = r.End
	}
	if cursor != 172800 {
		t.Fatal("incomplete coverage")
	}
	if c, err := Plan([]span.Span{a, b}, input); err != nil || len(c.Remove)+len(c.Put) != 0 {
		t.Fatal("equal candidate displaced an existing source")
	}
	for _, rows := range [][]span.Span{{a, crossing}, {b, a}, {{}}} {
		c, err := Plan(rows, input)
		if err != ErrInvalidHistory || len(c.Remove)+len(c.Put) != 0 {
			t.Fatal("invalid existing rows accepted")
		}
	}
	if _, err := Plan(nil, []span.Span{{}}); err != span.ErrInvalid {
		t.Fatal("invalid input accepted")
	}
}
