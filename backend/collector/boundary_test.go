package collector_test

import (
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
)

func atMillis(at time.Time, ms int) observe.Sample {
	p := sample(at, 0)
	p.At = at.Add(time.Duration(ms) * time.Millisecond)
	p.Tick = uint64(100000 + ms)
	return p
}

func TestContinuousPollingDrift(t *testing.T) {
	for _, step := range []int{1000, 1001, 1004, 1005, 1010, 1016, 1500} {
		s := open(t, ":memory:", rules())
		replay(t, s, start, 601, func(i int, p *observe.Sample) {
			if i > 0 {
				*p = atMillis(start, i*step)
			}
		})
		d := day(t, s, start)
		want := int64(601*step/1000 - 1)
		if d.Unified.TotalSeconds != 1 || seconds(d, activity.ReasonActive) != 1 ||
			seconds(d, activity.ReasonDeductedIdle) != want {
			t.Fatalf("interval %d ms, want 1 active and %d deducted, got %v", step, want, d.Details)
		}
	}
}

func TestIdleBoundaryAtMidnight(t *testing.T) {
	midnight := start.Truncate(24 * time.Hour).Add(24 * time.Hour)
	at := midnight.Add(-150 * time.Second)
	for _, phase := range []int{0, 1, 250, 499, 500, 750, 999} {
		for _, idle := range []int{299, 300} {
			s := open(t, ":memory:", rules())
			change := replay(t, s, at, idle, func(i int, p *observe.Sample) {
				// Drift to 23:59:59.999, then sample at 00:00:01.000.
				ms := i*1000 + min(999, phase+max(0, i)*10)
				if i >= 150 {
					ms++
				}
				*p = atMillis(at, ms)
				p.Input = uint32(100000 + phase)
				if i < 0 {
					p.Input = uint32(p.Tick)
				}
				// A two-sample switch straddles midnight. Only those
				// matching endpoints can establish the intervening idle.
				if i == 149 || i == 150 {
					p.App, p.Browser = "Chrome", true
				}
			})
			a, b := day(t, s, at), day(t, s, midnight)
			wantA, wantB := int64(150), int64(150)
			reason := activity.ReasonShortIdle
			if idle == 300 {
				wantA, wantB = 1, 0
				reason = activity.ReasonDeductedIdle
			}
			if a.Unified.TotalSeconds != wantA || b.Unified.TotalSeconds != wantB ||
				seconds(a, activity.ReasonActive) != 1 || seconds(a, reason)+seconds(b, reason) != int64(idle) ||
				!change.Start.Before(midnight) || !change.End.After(midnight) {
				t.Fatalf("phase %d, idle %d: %v %v", phase, idle, a.Details, b.Details)
			}
			if idle == 299 && (len(a.AppsRanking) != 2 || len(b.AppsRanking) != 2 ||
				a.AppsRanking[1].Seconds != 1 || b.AppsRanking[1].Seconds != 2 ||
				a.AppsRanking[1].Name != "Chrome" || b.AppsRanking[1].Name != "Chrome") {
				t.Fatal("wrong switch boundaries")
			}
		}
	}
}

func TestNewInputOnBoundaryAfterIdle(t *testing.T) {
	for _, n := range []int{299, 300} {
		s := open(t, ":memory:", rules())
		drive(t, s, func(_ *collector.Session, k observe.Sink) {
			for i := -1; i < n; i++ {
				p := atMillis(start, i*1000+999)
				p.Input = 100999
				if i < 0 {
					p.Input = uint32(p.Tick)
				}
				submit(k, p)
			}
			// The fresh input belongs to the right endpoint. The last
			// whole second between samples is still part of the idle run.
			p := atMillis(start, (n+1)*1000)
			p.Input = uint32(p.Tick)
			submit(k, p, within(p, 1000))
		})
		d := day(t, s, start)
		want := activity.ReasonShortIdle
		if n == 300 {
			want = activity.ReasonDeductedIdle
		}
		if seconds(d, activity.ReasonActive) != 2 || seconds(d, want) != int64(n) {
			t.Fatal(d.Details)
		}
	}
}

func TestCrossedSecondDoesNotRepeatInput(t *testing.T) {
	s := open(t, ":memory:", rules())
	drive(t, s, func(_ *collector.Session, k observe.Sink) {
		p := atMillis(start, -1)
		p.Input = uint32(p.Tick)
		submit(k, p)
		for _, ms := range []int{999, 2000, 3000} {
			p = atMillis(start, ms)
			p.Input = 100999
			submit(k, p)
		}
	})
	d := day(t, s, start)
	if seconds(d, activity.ReasonActive) != 1 || seconds(d, activity.ReasonShortIdle) != 2 || d.Unified.TotalSeconds != 3 {
		t.Fatal(d.Details)
	}
}

func TestContinuousMutedVideoWithDrift(t *testing.T) {
	for _, phase := range []int{0, 123, 999} {
		s := open(t, ":memory:", rules())
		const step = 1016
		drive(t, s, func(_ *collector.Session, k observe.Sink) {
			for i := 0; i <= 601; i++ {
				p := atMillis(start, phase+i*step)
				p.App, p.Browser, p.Video = "Chrome", true, true
				submit(k, p)
			}
		})
		d := day(t, s, start)
		want := int64((phase + 601*step) / 1000)
		if d.Unified.TotalSeconds != want || seconds(d, activity.ReasonVideo) != want ||
			len(d.Unified.Timeline) != 1 || !d.Unified.Timeline[0].Start.Equal(start) ||
			!d.Unified.Timeline[0].End.Equal(start.Add(time.Duration(want)*time.Second)) {
			t.Fatalf("phase %d, want %d, got %v", phase, want, d.Details)
		}
	}
}

func TestCrossedSecondNeedsTouchingStartupEvidence(t *testing.T) {
	for _, history := range []string{"none", "touching", "gap", "locked"} {
		t.Run(history, func(t *testing.T) {
			s := open(t, ":memory:", rules())
			midnight := start.Truncate(24 * time.Hour)
			if history != "none" {
				e := activity.Event{Start: midnight.Add(-298 * time.Second), End: midnight, App: "Editor", State: activity.Idle}
				if history == "gap" {
					e.End = midnight.Add(-time.Second)
				}
				if history == "locked" {
					e.State, e.App = activity.Locked, ""
				}
				if err := s.Record(t.Context(), e); err != nil {
					t.Fatal(err)
				}
			}
			drive(t, s, func(_ *collector.Session, k observe.Sink) {
				submit(k, atMillis(midnight, 999), atMillis(midnight, 2000))
			})
			d := day(t, s, midnight)
			want := activity.ReasonUnknown
			if history == "touching" {
				want = activity.ReasonDeductedIdle
				if prev := day(t, s, midnight.Add(-time.Second)); seconds(prev, want) != 298 {
					t.Fatal(prev.Details)
				}
			}
			if d.Unified.TotalSeconds != 0 || seconds(d, want) != 2 ||
				reasonAt(t, d, midnight.Add(2*time.Second)) != activity.ReasonUnobserved {
				t.Fatal(d.Details)
			}
		})
	}
}
