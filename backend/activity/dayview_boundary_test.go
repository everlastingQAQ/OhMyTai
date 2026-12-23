package activity_test

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	a "ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
)

func TestDayViewSingleRead(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	idle := site(0, 299, "learn.example")
	idle.State = a.Idle
	record(t, s, idle)
	reads := a.ObserveReadsForTest(s, func() {
		// The SELECT finished but ReadDay has not yet classified the idle run.
		record(t, s, event(299, 300, a.BackgroundAudio))
	})
	read := func() dayview.Day {
		t.Helper()
		v, err := dayview.ReadDay(t.Context(), s, morning.Format(time.DateOnly), morning.Location())
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	first := read()
	if reads() != 1 || first.Snapshot.Unified.TotalSeconds != 299 || first.Snapshot.Unified.Ranking[0].Seconds != 299 ||
		first.Snapshot.AppsRanking[0].Seconds != 299 || first.Snapshot.Details[1].Reason != a.ReasonShortIdle ||
		first.Targets[first.Keys.Unified[0]].Name != "learn.example" || first.Targets[first.Keys.Apps[0]].Name != "Browser" {
		t.Fatal("first view mixed reads")
	}
	next := read()
	if reads() != 2 || next.Snapshot.Unified.TotalSeconds != 0 || next.Snapshot.Details[1].Reason != a.ReasonDeductedIdle ||
		len(next.Targets)+len(next.Keys.Unified)+len(next.Keys.Apps) != 0 {
		t.Fatal("next view missed new evidence")
	}
}

func TestDayViewCancelDuringRead(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	record(t, s, event(0, 60, a.Active))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reads := a.ObserveReadsForTest(s, cancel)
	got, err := dayview.ReadDay(ctx, s, morning.Format(time.DateOnly), morning.Location())
	if err != context.Canceled || !reflect.DeepEqual(got, dayview.Day{}) || reads() != 1 {
		t.Fatal("partial or repeated read on cancellation")
	}
}

type cancelAfterCheck struct {
	context.Context
	armed  atomic.Bool
	cancel context.CancelFunc
}

func (c *cancelAfterCheck) Err() error {
	// Let the first check after the SELECT see success, then cancel as
	// that check returns, before the remaining day processing.
	if c.armed.Swap(false) {
		defer c.cancel()
	}
	return c.Context.Err()
}

func TestDayViewCancelAfterReadCheck(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	record(t, s, event(0, 60, a.Active))
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx := &cancelAfterCheck{Context: parent, cancel: cancel}
	reads := a.ObserveReadsForTest(s, func() { ctx.armed.Store(true) })
	got, err := dayview.ReadDay(ctx, s, morning.Format(time.DateOnly), morning.Location())
	if reads() != 1 || parent.Err() != context.Canceled {
		t.Fatal("expected cancellation after one successful read")
	}
	if err != context.Canceled || !reflect.DeepEqual(got, dayview.Day{}) {
		t.Fatal("ignored late cancellation or returned partial data")
	}
}
