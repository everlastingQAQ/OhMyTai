package recording

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/timeline"
)

func one(i int64) timeline.Span {
	return timeline.Span{Start: i, End: i + 1, Candidates: []timeline.Candidate{{State: timeline.Active, App: fmt.Sprint(i % 2)}}}
}

func TestBudgetFollowsBatch(t *testing.T) {
	for _, byBytes := range []bool{false, true} {
		for _, result := range []activity.Outcome{activity.NotStarted, activity.CleanRollback, activity.RollbackFailed, activity.CommitUnknown} {
			seconds, size := 15, MaxBytes
			if byBytes {
				seconds, size = MaxSeconds, 15*cost(one(0))
			}
			p := NewPending(seconds, size)
			for i := range 15 {
				p.Push(one(int64(i)))
				p.admit(false)
			}
			if !p.Begin() {
				t.Fatal("refused")
			}
			for i := 15; i < 19; i++ {
				p.Push(one(int64(i)))
			}
			p.Resolve(result, "")
			p.Push(one(19))
			p.Status("verifying", "unknown")
			if got := p.Snapshot(activity.Activity{}); got.State != "verifying" || !got.Full || !got.NearCapacity || got.PendingSeconds != 15 || got.PendingBytes != 15*cost(one(0)) || got.LostConfirmed != 5 {
				t.Fatal(got)
			}
			p.Abandon()
			got := p.Snapshot(activity.Activity{})
			if got.PendingSeconds != 0 || got.PendingBytes != 0 || got.Unconfirmed+got.LostConfirmed != 20 || (got.Unconfirmed == 15) != (result == activity.CommitUnknown) {
				t.Fatal(got)
			}
			if p.Finish() != ErrWrite {
				t.Fatal("loss hidden")
			}
		}
	}
}

func TestLossBoundsAndIsolation(t *testing.T) {
	p := NewPending(1, MaxBytes)
	g := one(0)
	g.Candidates[0].Domain = strings.Repeat("x", 100)
	p.Push(g)
	g.Candidates[0].Domain = "modified"
	first, _ := p.next()
	if first.Candidates[0].Domain == "modified" {
		t.Fatal("aliased input")
	}
	for i := range 40 {
		p.Push(one(int64(2*i + 1)))
	}
	losses := p.Losses()
	sum := 0
	for i, x := range losses {
		if i > 0 && !losses[i-1].End.Before(x.Start) {
			t.Fatal("unordered")
		}
		if !x.Mixed && x.End.Sub(x.Start) != time.Duration(x.Seconds)*time.Second {
			t.Fatal(x)
		}
		sum += x.Seconds
	}
	if len(losses) != 16 || sum != 40 {
		t.Fatal(losses)
	}
	p.Abandon()
	if p.Finish() != ErrWrite {
		t.Fatal("loss")
	}
}

type stall struct {
	Handle
	entered, release chan struct{}
	result           activity.Outcome
}

func (*stall) DayDetails(context.Context, time.Time) ([]activity.Detail, error) { return nil, nil }
func (f *stall) Record(context.Context, ...activity.Event) (activity.Attempt, error) {
	close(f.entered)
	<-f.release
	if f.result == activity.Committed {
		return activity.Attempt{Outcome: f.result, Trusted: true}, nil
	}
	return activity.Attempt{Outcome: f.result}, activity.ErrStorage
}

func TestAbandonAwaitsLateResult(t *testing.T) {
	for _, o := range []activity.Outcome{activity.Committed, activity.CleanRollback, activity.RollbackFailed, activity.CommitUnknown} {
		for _, extra := range []int{0, 3} {
			p := NewPending(MaxSeconds, MaxBytes)
			f := &stall{entered: make(chan struct{}), release: make(chan struct{}), result: o}
			for i := range 15 + extra {
				p.Push(one(int64(i)))
			}
			p.End()
			n := 0
			done := make(chan struct{})
			go func() { p.Run(f, func(Batch) { n++ }); close(done) }()
			<-f.entered
			p.Abandon()
			a := p.Snapshot(activity.Activity{})
			if a.LostConfirmed != extra || a.PendingSeconds != 15 || a.Unconfirmed != 0 {
				t.Fatal(a)
			}
			select {
			case <-done:
				t.Fatal("returned early")
			default:
			}
			close(f.release)
			<-done
			err := p.Finish()
			wantClass := "io"
			switch o {
			case activity.Committed:
				wantClass = ""
			case activity.CommitUnknown:
				wantClass = "unknown"
			}
			if p.LastClass() != wantClass {
				t.Fatal("late failure", p.LastClass(), o)
			}
			a = p.Snapshot(activity.Activity{})
			if a.LostConfirmed+a.Unconfirmed+a.CommittedSeconds != 15+extra || a.PendingSeconds != 0 || (n == 1) != (o == activity.Committed) || (a.Unconfirmed == 15) != (o == activity.CommitUnknown) || (err == nil) != (o == activity.Committed && extra == 0) {
				t.Fatal(a, n, err)
			}
		}
	}
}
