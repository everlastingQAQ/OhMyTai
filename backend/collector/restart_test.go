package collector_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
)

func TestRestartAtMidnightAndLateDeduction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "days.db")
	at := time.Date(2026, 12, 1, 23, 56, 59, 0, time.UTC)
	midnight := at.Add(181 * time.Second)
	s := open(t, path, rules())
	replay(t, s, at, 181, func(i int, p *observe.Sample) {
		if i > 0 {
			p.Input = 100000
		}
	})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open(t, path, rules())
	appendIdle := func(from, to int) collector.Change {
		t.Helper()
		session, err := collector.StartSource(t.Context(), s, source(func(_ context.Context, sink observe.Sink) error {
			for i := from; i <= to; i++ {
				p := sample(midnight, i)
				p.Tick += 181000
				p.Input = 100000
				sink.Submit(sink.Gate(), p)
			}
			return nil
		}), false)
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Wait(); err != nil {
			t.Fatal(err)
		}
		return <-session.Changes()
	}
	appendIdle(0, 119)
	if day(t, s, at).Unified.TotalSeconds != 181 || day(t, s, midnight).Unified.TotalSeconds != 119 {
		t.Fatal("lost short idle on restart")
	}
	c := appendIdle(119, 120)
	if !c.Start.Before(midnight) || day(t, s, at).Unified.TotalSeconds != 1 || day(t, s, midnight).Unified.TotalSeconds != 0 {
		t.Fatal("previous date not corrected")
	}
}

func TestSleepUnknownAndGap(t *testing.T) {
	s := open(t, ":memory:", rules())
	replay(t, s, start, 15, func(i int, p *observe.Sample) {
		p.Video = i >= 0
		switch i {
		case 1, 2:
			p.Sleeping = true
			p.Locked = true
		case 3:
			p.Locked = true
		case 4, 5:
			p.Invalid = true
		case 7:
			p.Lost = true
		case 8:
			p.App = ""
		case 9:
			p.Input = 108000
			p.Video = false
		}
	})
	d := day(t, s, start)
	if seconds(d, activity.ReasonSleeping) != 2 || seconds(d, activity.ReasonLocked) != 1 || d.Unified.TotalSeconds != 7 {
		t.Fatal(d.Details)
	}
}

func TestClosedStoreFailureStopsSession(t *testing.T) {
	s := open(t, ":memory:", rules())
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	run, err := collector.StartSource(t.Context(), s, source(func(ctx context.Context, sink observe.Sink) error {
		for i := 0; i < 100; i++ {
			if !sink.Submit(sink.Gate(), sample(start, i)) {
				return ctx.Err()
			}
		}
		return nil
	}), false)
	if err != nil || run.Wait() != collector.ErrWrite {
		t.Fatal("failure not reported")
	}
	if _, ok := <-run.Changes(); ok {
		t.Fatal("notification on failed commit")
	}
}
