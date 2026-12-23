package activity

import (
	"context"
	"reflect"
	"testing"
	"time"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
	"ohmytai/backend/activity/internal/sqlitestore"
)

type observedStorage struct {
	storage
	reads, writes int
	afterRead     func()
	failure       error
}

func (o *observedStorage) Intersect(ctx context.Context, r span.Range) ([]span.Span, error) {
	o.reads++
	rows, err := o.storage.Intersect(ctx, r)
	if err != nil {
		return nil, err
	}
	if o.afterRead != nil {
		o.afterRead()
	}
	return rows, o.failure
}

func (o *observedStorage) Update(ctx context.Context, edit func(record.Editor) error) error {
	o.writes++
	return o.storage.Update(ctx, edit)
}

// ObserveReadsForTest lets external tests exercise the real SQLite read
// boundary without exposing the store's internals in a production build.
func ObserveReadsForTest(s *Store, afterFirst func()) func() int {
	db := &observedStorage{storage: s.db}
	db.afterRead = func() {
		db.afterRead = nil
		afterFirst()
	}
	s.db = db
	return func() int { return db.reads }
}

func TestPublicStorageBoundary(t *testing.T) {
	ctx := t.Context()
	date := time.Unix(0, 0).UTC()
	s, err := Open(":memory:", Rules{Apps: map[string]Rule{"Editor": {}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	db := &observedStorage{storage: s.db}
	s.db = db
	idle := Event{Start: date, End: date.Add(299 * time.Second), App: "Editor", State: Idle}
	if err := s.Record(ctx, idle, Event{}); err != ErrEvent || db.writes != 0 {
		t.Fatal("invalid batch touched storage")
	}
	if _, err := s.Day(ctx, date, 255); err != ErrView || db.reads != 0 {
		t.Fatal("invalid view touched storage")
	}
	if err := s.Record(ctx, idle); err != nil {
		t.Fatal(err)
	}
	// Insert the 300th second immediately after the SELECT returns. This
	// would deadlock on a retained connection or split a multi-read result.
	db.afterRead = func() {
		db.afterRead = nil
		if err := s.Record(ctx, Event{Start: idle.End, End: idle.End.Add(time.Second), State: BackgroundAudio}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := s.ReadDay(ctx, date)
	if err != nil || db.reads != 1 || first.Unified.TotalSeconds != 299 ||
		first.Unified.Ranking[0].Seconds != 299 || first.AppsRanking[0].Seconds != 299 ||
		first.Details[0].Reason != ReasonShortIdle || !first.Details[0].End.Equal(idle.End) {
		t.Fatalf("split snapshot: reads %d, %+v, %v", db.reads, first, err)
	}
	next, err := s.ReadDay(ctx, date)
	if err != nil || db.reads != 2 || next.Unified.TotalSeconds != 0 || len(next.Unified.Ranking)+len(next.AppsRanking) != 0 || next.Details[0].Reason != ReasonDeductedIdle {
		t.Fatal("new evidence missed")
	}
	if _, err := s.Day(ctx, date, AppsOnly); err != nil || db.reads != 3 {
		t.Fatal("unexpected report read count")
	}
	if _, err := s.DayDetails(ctx, date); err != nil || db.reads != 4 {
		t.Fatal("unexpected details read count")
	}
	db.failure = sqlitestore.ErrIncompatible
	if day, err := s.ReadDay(ctx, date); err != ErrIncompatible || !reflect.DeepEqual(day, DaySnapshot{}) {
		t.Fatal("partial snapshot leaked")
	}
	if day, err := s.Day(ctx, date, Unified); err != ErrIncompatible || !reflect.DeepEqual(day, Report{}) {
		t.Fatal("partial report leaked")
	}
	if d, err := s.DayDetails(ctx, date); err != ErrIncompatible || d != nil {
		t.Fatal("partial details leaked")
	}
}

func TestPublishedStopReasons(t *testing.T) {
	// Include the legacy cause, which cannot be submitted as an Event.
	want := map[span.StopCause]Reason{
		span.LegacyStop: 0, span.Unknown: 1, span.Locked: 2,
		span.Sleeping: 3, span.Excluded: 4, span.Paused: 5,
	}
	s, err := Open(":memory:", Rules{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	for i, c := range span.StopCauses() {
		code, ok := want[c]
		if !ok {
			t.Errorf("missing public reason for cause %d", c)
			continue
		}
		delete(want, c)
		start := int64(i) * 86400
		v, err := span.Stopped(span.Range{Start: start, End: start + 86400}, c)
		if err != nil {
			t.Fatal(err)
		}
		if err := record.Write(ctx, s.db, []span.Span{v}); err != nil {
			t.Fatal(err)
		}
		day, err := s.ReadDay(ctx, time.Unix(start, 0).UTC())
		if err != nil || len(day.Details) != 1 || day.Details[0].Reason != code ||
			day.Unified.TotalSeconds != 0 || len(day.Unified.Timeline) != 0 {
			t.Errorf("cause %d: expected one anonymous day with reason %d, got %+v %v", c, code, day, err)
		}
	}
	if len(want) > 0 {
		t.Errorf("missing causes: %v", want)
	}
}

func TestPublishedCategories(t *testing.T) {
	want := map[Category]bool{Other: true, Work: true, Study: true, Communication: true, Entertainment: true}
	ctx := t.Context()
	for _, c := range span.Categories() {
		category := Category(c)
		if !want[category] {
			t.Errorf("missing public category for %q", c)
		}
		delete(want, category)
		s, err := Open(":memory:", Rules{
			Apps:    map[string]Rule{"Editor": {Category: category}, "Browser": {}},
			Domains: map[string]Rule{"host.example": {Category: category}},
		})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Unix(0, 0).UTC()
		app := Event{Start: start, End: start.Add(time.Second), State: Active, App: "Editor"}
		site := Event{Start: app.End, End: app.End.Add(time.Second), State: Active, App: "Browser", Domain: "host.example"}
		if err := s.Record(ctx, app, site); err != nil {
			t.Fatal(err)
		}
		day, err := s.ReadDay(ctx, app.Start)
		if err != nil || day.Unified.CategorySeconds[category] != 2 {
			t.Errorf("category %q not preserved: %+v %v", c, day, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if len(want) > 0 {
		t.Errorf("missing categories: %v", want)
	}
}
