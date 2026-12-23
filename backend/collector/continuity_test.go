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

// drive uses the same public sink, control gates and writer as the native source.
func drive(t *testing.T, s *activity.Store, fn func(*collector.Session, observe.Sink)) {
	t.Helper()
	ready := make(chan *collector.Session, 1)
	h, err := collector.StartSource(t.Context(), s, source(func(_ context.Context, k observe.Sink) error {
		fn(<-ready, k)
		return nil
	}), false)
	if err != nil {
		t.Fatal(err)
	}
	ready <- h
	if err := h.Wait(); err != nil {
		t.Fatal(err)
	}
}

func submit(k observe.Sink, ps ...observe.Sample) {
	for _, p := range ps {
		if !k.Submit(k.Gate(), p) {
			return
		}
	}
}

func TestBackgroundContinuityAcrossRestart(t *testing.T) {
	for _, at := range []time.Time{start, start.Truncate(24 * time.Hour).Add(24 * time.Hour)} {
		for _, browser := range []bool{false, true} {
			for _, restart := range []bool{false, true} {
				r := rules()
				r.Domains = map[string]activity.Rule{"ai.example": {Policy: activity.InputOnly}}
				path := filepath.Join(t.TempDir(), "bridge.db")
				s := open(t, path, r)
				frame := func(i int) observe.Sample {
					p := sample(at.Add(-300*time.Second), i)
					if i > 0 {
						p.Input = 100000
					}
					if i == 299 {
						p.App = "AI"
						if browser {
							p.App, p.Browser, p.Mode, p.Domain = "Chrome", true, observe.Ordinary, "ai.example"
						}
					}
					return p
				}
				drive(t, s, func(_ *collector.Session, k observe.Sink) {
					for i := -1; i <= 300; i++ {
						submit(k, frame(i))
					}
					if !restart {
						submit(k, frame(301))
					}
				})
				if restart {
					if err := s.Close(); err != nil {
						t.Fatal(err)
					}
					s = open(t, path, r)
					drive(t, s, func(_ *collector.Session, k observe.Sink) { submit(k, frame(300), frame(301)) })
				}
				before := day(t, s, at.Add(-time.Second))
				total := before.Unified.TotalSeconds
				idle := seconds(before, activity.ReasonDeductedIdle)
				if at.Hour() == 0 {
					after := day(t, s, at)
					total += after.Unified.TotalSeconds
					idle += seconds(after, activity.ReasonDeductedIdle)
				}
				if total != 1 || idle != 299 || seconds(before, activity.ReasonBackground) != 1 {
					t.Fatalf("at %v browser %t restart %t: total=%d idle=%d", at, browser, restart, total, idle)
				}
			}
		}
	}
}

func TestColdStartDoesNotResumeWithoutTouchingIdle(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state activity.State
		gap   int
	}{
		{"empty", activity.Unknown, 0}, {"gap", activity.BackgroundAudio, 1}, {"paused", activity.Paused, 0}, {"locked", activity.Locked, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := open(t, ":memory:", rules())
			if tc.name != "empty" {
				end := start.Add(-time.Duration(tc.gap) * time.Second)
				if err := s.Record(t.Context(), activity.Event{Start: end.Add(-time.Second), End: end, State: tc.state}); err != nil {
					t.Fatal(err)
				}
			}
			drive(t, s, func(_ *collector.Session, k observe.Sink) { submit(k, sample(start, 0), sample(start, 1)) })
			if v := day(t, s, start); v.Unified.TotalSeconds != 0 || seconds(v, activity.ReasonUnknown) != 1 {
				t.Fatal(v.Details)
			}
		})
	}
}
