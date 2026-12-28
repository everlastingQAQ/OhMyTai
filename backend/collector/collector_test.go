package collector_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
)

type source func(context.Context, observe.Sink) error

func (f source) Run(ctx context.Context, s observe.Sink) error { return f(ctx, s) }

var start = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func rules() activity.Rules {
	return activity.Rules{Apps: map[string]activity.Rule{
		"Editor": {}, "Chrome": {}, "AI": {Policy: activity.InputOnly}, "ExcludedApp": {Policy: activity.Exclude},
	}}
}
func open(t *testing.T, path string, r activity.Rules) *activity.Store {
	t.Helper()
	s, err := activity.Open(path, r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func day(t *testing.T, s *activity.Store, at time.Time) activity.DaySnapshot {
	t.Helper()
	v, err := dayview.ReadDay(t.Context(), s, at.Format(time.DateOnly), time.UTC)
	if err != nil || v.Version != 2 || len(v.Zone) != 1 || len(v.Keys.Apps) != len(v.Snapshot.Unified.Timeline) || len(v.Keys.Unified) != len(v.Keys.Apps) {
		t.Fatalf("V2 %v", err)
	}
	for _, ranking := range [][]activity.Usage{v.Snapshot.Unified.Ranking, v.Snapshot.AppsRanking} {
		var n int64
		for _, r := range ranking {
			n += r.Seconds
		}
		if n != v.Snapshot.Unified.TotalSeconds {
			t.Fatal("ranking double count")
		}
	}
	return v.Snapshot
}

func sample(at time.Time, i int) observe.Sample {
	tick := uint64(100000 + i*1000)
	return observe.Sample{At: at.Add(time.Duration(i) * time.Second), Tick: tick, Input: uint32(tick), App: "Editor"}
}

// keepUp waits while much is still to be written. A test hands seconds over
// far faster than the one a second of a real source, and the writer holds an
// hour of them at most: what comes on top is counted lost.
func keepUp(run *collector.Session) {
	for run.WriteState().PendingSeconds > 1000 {
		time.Sleep(time.Millisecond)
	}
}

func replay(t *testing.T, s *activity.Store, at time.Time, n int, setup func(int, *observe.Sample)) collector.Change {
	t.Helper()
	var run *collector.Session
	started := make(chan struct{})
	run, err := collector.StartSource(t.Context(), s, source(func(ctx context.Context, sink observe.Sink) error {
		<-started
		for i := -1; i <= n; i++ {
			keepUp(run)
			p := sample(at, i)
			setup(i, &p)
			if !sink.Submit(sink.Gate(), p) {
				return ctx.Err()
			}
		}
		return nil
	}), false)
	if err != nil {
		t.Fatal(err)
	}
	close(started)
	if err := run.Wait(); err != nil {
		t.Fatal(err)
	}
	c := <-run.Changes()
	return c
}

func seconds(d activity.DaySnapshot, r activity.Reason) (n int64) {
	for _, v := range d.Details {
		if v.Reason == r {
			n += v.End.Unix() - v.Start.Unix()
		}
	}
	return
}

func TestMutedVideoNoSites(t *testing.T) {
	s := open(t, ":memory:", rules())
	replay(t, s, start, 3600, func(i int, p *observe.Sample) {
		if i >= 1200 {
			p.App = "Chrome"
			p.Browser = true
			p.Video = true
			p.Input = 1299000
		}
		if i >= 3000 {
			p.Locked = true
		}
	})
	d := day(t, s, start)
	if d.Unified.TotalSeconds != 3000 || seconds(d, activity.ReasonVideo) != 1800 || seconds(d, activity.ReasonActive) != 1200 || seconds(d, activity.ReasonLocked) != 600 {
		t.Fatal(d.Details)
	}
}

func TestInputOnlyAndBackground(t *testing.T) {
	s := open(t, ":memory:", rules())
	replay(t, s, start, 601, func(i int, p *observe.Sample) {
		if i > 0 {
			p.Input = 100000
		} // no foreground input from background music
		if i > 300 {
			p.App = "AI"
			p.Video = true
		}
	})
	d := day(t, s, start)
	if d.Unified.TotalSeconds != 1 || seconds(d, activity.ReasonDeductedIdle) != 300 || seconds(d, activity.ReasonBackground) != 300 {
		t.Fatal(d.Details)
	}
}

func TestMidnightAndInvalidation(t *testing.T) {
	for _, n := range []int{299, 300} {
		at := time.Date(2026, 12, 1, 23, 56, 59, 0, time.UTC)
		s := open(t, ":memory:", rules())
		c := replay(t, s, at, 1+n, func(i int, p *observe.Sample) {
			if i > 0 {
				p.Input = 100000
			}
			if i > 100 {
				p.App = "Chrome"
				p.Browser = true
			}
		})
		before, after := day(t, s, at), day(t, s, at.Add(time.Hour))
		if n == 299 && (before.Unified.TotalSeconds != 181 || after.Unified.TotalSeconds != 119) ||
			n == 300 && (before.Unified.TotalSeconds != 1 || after.Unified.TotalSeconds != 0) {
			t.Fatal(n, before.Details, after.Details)
		}
		if c.Start.After(at.Add(-activity.IdleLimit)) || c.End.Before(at.Add(time.Duration(1+n)*time.Second+activity.IdleLimit)) {
			t.Fatal("missing refresh", c)
		}
	}
}

func TestOneForegroundTwoRankings(t *testing.T) {
	s := open(t, ":memory:", rules())
	replay(t, s, start, 2102, func(i int, p *observe.Sample) {
		if i == 2 || i == 3 {
			return
		}
		p.App = "Chrome"
		p.Browser = true
		p.Mode = observe.Ordinary
		if i < 1202 {
			p.Domain = "WWW.learn.example"
		} else if i < 1802 {
			p.Domain = "learn.example"
		}
	})
	d := day(t, s, start)
	if d.Unified.TotalSeconds != 2102 || len(d.Unified.Ranking) != 4 || d.AppsRanking[0].Seconds != 2100 || d.AppsRanking[1].Seconds != 2 ||
		d.Unified.Ranking[0].Name != "www.learn.example" || d.Unified.Ranking[0].Seconds != 1200 || d.Unified.Ranking[1].Seconds != 600 || d.Unified.Ranking[2].Seconds != 300 {
		t.Fatal(d)
	}
}

func TestPrivacyAndRestrictedFallback(t *testing.T) {
	dir := t.TempDir()
	r := rules()
	r.Domains = map[string]activity.Rule{"private.example": {Policy: activity.Exclude}, "ai.example": {Policy: activity.InputOnly}}
	s := open(t, filepath.Join(dir, "s.db"), r)
	replay(t, s, start, 8, func(i int, p *observe.Sample) {
		p.App = "Chrome"
		p.Browser = true
		p.Video = true
		p.Mode = observe.Ordinary
		switch i {
		case 0:
			p.Mode = observe.Private
			p.Domain = "hidden.example"
		case 1:
			p.Mode = observe.Unverified
			p.Domain = "hidden.example"
		case 2:
			p.Domain = "child.private.example"
		case 3:
			p.App = "ExcludedApp"
			p.Domain = "hidden.example"
		case 4:
			p.Domain = "https://marker.example/hidden"
		case 5:
			p.App = "unregistered-marker"
		}
	})
	d := day(t, s, start)
	if d.Unified.TotalSeconds != 0 || seconds(d, activity.ReasonExcluded) != 2 {
		t.Fatal(d.Details)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []string{"chrome", "excludedapp", "marker", ".example", "hidden"} {
			if bytes.Contains(bytes.ToLower(b), []byte(m)) {
				t.Fatal("forbidden data persisted")
			}
		}
	}
}

func TestRestartClockRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	s := open(t, path, rules())
	replay(t, s, start, 10, func(i int, p *observe.Sample) {})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open(t, path, rules())
	replay(t, s, start.Add(-5*time.Second), 20, func(i int, p *observe.Sample) { p.Locked = true })
	d := day(t, s, start)
	if d.Unified.TotalSeconds != 10 || seconds(d, activity.ReasonLocked) != 5 {
		t.Fatal(d.Details)
	}
}

func TestPauseLockAndStaleGate(t *testing.T) {
	s := open(t, ":memory:", rules())
	ready := make(chan *collector.Session, 1)
	session, err := collector.StartSource(t.Context(), s, source(func(ctx context.Context, sink observe.Sink) error {
		run := <-ready
		old := sink.Gate()
		for i := -1; i <= 10; i++ {
			p := sample(start, i)
			if i == 1 {
				run.Pause()
			}
			if i == 4 {
				run.Resume()
			}
			if i >= 2 && i < 6 {
				p.Locked = true
			}
			if i == 7 {
				p.Input = 106000
			}
			if i == 6 {
				sink.Submit(old, p)
			}
			sink.Submit(sink.Gate(), p)
		}
		return nil
	}), false)
	if err != nil {
		t.Fatal(err)
	}
	ready <- session
	if err := session.Wait(); err != nil {
		t.Fatal(err)
	}
	d := day(t, s, start)
	if seconds(d, activity.ReasonPaused) != 3 || seconds(d, activity.ReasonLocked) != 2 || d.Unified.TotalSeconds != 3 {
		t.Fatal(d.Details)
	}
}
func TestFailureAndCancellation(t *testing.T) {
	for _, stop := range []bool{false, true} {
		s := open(t, ":memory:", rules())
		ctx, cancel := context.WithCancel(t.Context())
		ready := make(chan struct{})
		run, err := collector.StartSource(ctx, s, source(func(ctx context.Context, sink observe.Sink) error {
			close(ready)
			<-ctx.Done()
			return ctx.Err()
		}), true)
		if err != nil {
			t.Fatal(err)
		}
		<-ready
		if stop {
			err = run.Stop()
		}
		cancel()
		if err != nil || run.Wait() != nil || run.Stop() != nil {
			t.Fatal("shutdown")
		}
	}
	s := open(t, ":memory:", rules())
	run, err := collector.StartSource(t.Context(), s, source(func(context.Context, observe.Sink) error { return errors.New("untrusted detail") }), false)
	if err != nil || run.Wait() != collector.ErrSource {
		t.Fatal("unmasked source failure")
	}
}
