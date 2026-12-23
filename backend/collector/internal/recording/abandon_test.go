package recording

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"ohmytai/backend/activity"
)

// gateModel follows the Store's verification contract: a nil error from
// Applied means the gate lock has already published the version or restored
// the old view and lifted isolation. Every other result leaves it isolated.
// Stage pauses at the same points as the gate: before the final
// cancellation check, before and after settlement, and before the
// session accepts the verdict.
type gateModel struct {
	mu                        sync.Mutex
	present                   bool // actual result of the ambiguous commit
	unresolved, settled       bool
	version                   uint64
	seconds, writes, verifies int
	stage                     func(string)
}

func (*gateModel) DayDetails(context.Context, time.Time) ([]activity.Detail, error) {
	return nil, nil
}
func (*gateModel) Reconnect(context.Context) error { return nil }

func (g *gateModel) Record(_ context.Context, b ...activity.Event) (activity.Attempt, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.writes++
	if g.unresolved {
		return activity.Attempt{Stage: activity.StageGate}, activity.ErrUntrusted
	}
	if g.writes == 1 {
		if g.present {
			g.seconds += len(b)
		}
		g.unresolved = true
		return activity.Attempt{Outcome: activity.CommitUnknown, Stage: activity.StageCommit}, activity.ErrStorage
	}
	g.seconds += len(b)
	g.version++
	return activity.Attempt{Outcome: activity.Committed, Stage: activity.StageCommit, Trusted: true}, nil
}

func (g *gateModel) Applied(ctx context.Context, _ ...activity.Event) (bool, error) {
	g.mu.Lock()
	g.verifies++
	g.mu.Unlock()
	g.stage("before-check")
	if ctx.Err() != nil {
		return false, activity.ErrBusy
	}
	g.stage("before-leave")
	g.mu.Lock()
	g.unresolved, g.settled = false, true
	if g.present {
		g.version++
	}
	g.mu.Unlock()
	g.stage("after-leave")
	return g.present, nil
}

// Readable reports whether an ordinary read or a new lease would be admitted.
func (g *gateModel) readable() (bool, uint64, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.unresolved, g.version, g.seconds
}

type resolveHook struct {
	*Pending
	g *gateModel
}

func (o resolveHook) Resolve(r activity.Outcome, class string) bool {
	o.g.mu.Lock()
	verdict := o.g.settled && (r == activity.Committed || r == activity.NotStarted)
	o.g.mu.Unlock()
	if verdict {
		o.g.stage("before-resolve")
	}
	return o.Pending.Resolve(r, class)
}

// Abandon lands at each point of one verification whose commit actually
// succeeded or actually rolled back. The session's terminal record must
// match what the Store admits: an unconfirmed batch keeps it isolated,
// and a verdict the Store has already published is reported exactly once.
func TestAbandonDuringVerification(t *testing.T) {
	for round := range 3 {
		for _, stage := range []string{"before-check", "before-leave", "after-leave", "before-resolve"} {
			for _, present := range []bool{true, false} {
				t.Run(fmt.Sprintf("%d/%s/present=%t", round, stage, present), func(t *testing.T) {
					hit, release := make(chan struct{}), make(chan struct{})
					g := &gateModel{present: present}
					g.stage = func(s string) {
						if s == stage {
							close(hit)
							<-release
						}
					}
					p := NewPending(MaxSeconds, MaxBytes)
					var batch Batch
					for i := range 18 {
						p.Push(one(int64(i)))
					}
					for i := range 15 {
						p.next()
						p.admit(false)
						batch = append(batch, activity.Event{Start: time.Unix(int64(i), 0), End: time.Unix(int64(i)+1, 0), App: "Editor"})
					}
					retry := make(chan struct{})
					close(retry)
					saver := Saver{Handle: g, Owner: resolveHook{p, g}, Retry: retry}
					notices := 0
					done := make(chan error, 1)
					go func() {
						err := saver.Save(p.ctx, batch)
						if err == nil {
							notices++
						}
						done <- err
					}()
					<-hit
					if w := p.Snapshot(activity.Activity{}); w.PendingSeconds != 18 || w.Unconfirmed != 15 || w.State != "verifying" {
						t.Fatal("before abandon", w)
					}
					p.Abandon()
					if w := p.Snapshot(activity.Activity{}); w.Unconfirmed != 15 || w.LostConfirmed != 3 || w.CommittedSeconds != 0 {
						t.Fatal("after abandon", w)
					}
					select {
					case <-done:
						t.Fatal("returned before verification settled")
					default:
					}
					close(release)
					err := <-done
					finish := p.Finish()
					w := p.Snapshot(activity.Activity{})
					open, version, seconds := g.readable()
					t.Logf("save=%v C/L/N/P=%d/%d/%d/%d notices=%d open=%t v=%d seconds=%d writes=%d verifies=%d",
						err, w.CommittedSeconds, w.LostConfirmed, w.Unconfirmed, w.PendingSeconds, notices, open, version, seconds, g.writes, g.verifies)
					if finish != ErrWrite || w.PendingSeconds != 0 || w.PendingBytes != 0 || g.writes != 1 || g.verifies != 1 {
						t.Fatal("exit record")
					}
					if (w.Unconfirmed != 0) == open {
						t.Fatal("session and Store disagree on the unresolved batch")
					}
					want := [3]int{0, 3, 15} // C, L, N
					switch {
					case stage == "before-check":
					case present:
						want = [3]int{15, 3, 0}
					default:
						want = [3]int{0, 18, 0}
					}
					if got := [3]int{w.CommittedSeconds, w.LostConfirmed, w.Unconfirmed}; got != want {
						t.Fatal("C/L/N", got, want)
					}
					if notices != want[0]/15 || (err == nil) != (want[0] == 15) {
						t.Fatal("notices", notices, err)
					}
					if open && (version != uint64(want[0]/15) || seconds != want[0]) {
						t.Fatal("visible result", version, seconds)
					}
					if len(p.Losses()) != 1 || p.Losses()[0].Seconds != want[1] {
						t.Fatal("losses", p.Losses())
					}
				})
			}
		}
	}
}
