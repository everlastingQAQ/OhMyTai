package activity_test

import (
	"context"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	a "ohmytai/backend/activity"
)

func TestRestartAcrossMidnight(t *testing.T) {
	path := filepath.Join(t.TempDir(), "activity.sqlite")
	const midnight = 15 * 3600
	first := event(midnight-180, midnight, a.Idle)
	s := openStore(t, path, exampleRules())
	record(t, s, event(0, 60, a.Active), first)
	checkDay(t, s, morning, a.Unified, 240)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openStore(t, path, exampleRules())
	checkDay(t, s, morning, a.Unified, 240)
	next := at(midnight)
	checkDay(t, s, next, a.Unified, 0)
	record(t, s, first, event(midnight, midnight+119, a.Idle))
	checkDay(t, s, morning, a.Unified, 240)
	checkDay(t, s, next, a.Unified, 119)
	record(t, s, event(midnight+119, midnight+120, a.Idle))
	checkDay(t, s, morning, a.Unified, 60)
	checkDay(t, s, next, a.Unified, 0)
	before := details(t, s, morning, 86400, 60)
	after := details(t, s, next, 86400, 0)
	if before[len(before)-1].Reason != a.ReasonDeductedIdle || after[0].Reason != a.ReasonDeductedIdle {
		t.Fatal("restart lost the cross-midnight idle deduction")
	}
	// Only explicitly observed time after an interruption can be credited.
	record(t, s, event(midnight+1800, midnight+1810, a.Active))
	checkDay(t, s, next, a.Unified, 10)
}

func TestReplayAndConflictingScreens(t *testing.T) {
	events := []a.Event{
		event(0, 1800, a.ForegroundVideo), event(100, 200, a.Active),
		site(130, 300, "learn.example"), site(200, 400, "video.example"),
		event(270, 360, a.Locked), event(10, 25, a.Paused), event(1500, 1600, a.Sleeping),
		event(150, 270, a.Idle), event(2000, 2300, a.Idle),
	}
	const total = 1800 - 90 - 15 - 100
	s := openStore(t, ":memory:", exampleRules())
	record(t, s, events...)
	want := checkDay(t, s, morning, a.Unified, total)
	if want.CategorySeconds[a.Study] != 140 || want.CategorySeconds[a.Entertainment] != 40 {
		t.Fatal("wrong site winner for overlapping views")
	}
	rng := rand.New(rand.NewPCG(11, 90))
	for range 8 {
		s = openStore(t, ":memory:", exampleRules())
		rng.Shuffle(len(events), func(i, j int) { events[i], events[j] = events[j], events[i] })
		for _, v := range events {
			record(t, s, v)
		}
		if got := checkDay(t, s, morning, a.Unified, total); !reflect.DeepEqual(got, want) {
			t.Fatal("results depend on arrival order")
		}
		record(t, s, events...)

		if got := checkDay(t, s, morning, a.Unified, total); !reflect.DeepEqual(got, want) {
			t.Fatal("replay changed report")
		}
	}
}

func TestConcurrentIngestion(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			v := event(i*30, i*30+60, a.Active)
			if err := s.Record(t.Context(), v, v); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	r := checkDay(t, s, morning, a.Unified, 390)
	if len(r.Timeline) != 1 {
		t.Fatal("adjacent observations did not coalesce")
	}
}

func TestRejectedBatch(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	for _, invalid := range []a.Event{
		{}, event(0, 0, a.Active), event(1, 0, a.Idle), event(0, 86401, a.Active),
		event(0, 60, a.State(255)),
		{Start: at(0), End: at(1).Add(time.Nanosecond), State: a.Active, App: "Editor"},
	} {
		if err := s.Record(t.Context(), event(0, 20, a.Active), invalid); err != a.ErrEvent {
			t.Fatal("expected a validation error")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.Record(ctx, event(0, 20, a.Active)); err != context.Canceled {
		t.Fatal("expected canceled write")
	}
	if _, err := s.Day(t.Context(), morning, a.View(255)); err != a.ErrView {
		t.Fatal("expected invalid view")
	}
	checkDay(t, s, morning, a.Unified, 0)
}
