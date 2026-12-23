package activity

import (
	"context"
	"sync"
	"testing"
	"time"

	"ohmytai/backend/activity/internal/record"
)

// abandonAt cancels on the n-th Err call, either visibly to that call or
// immediately after it has been answered.
type abandonAt struct {
	context.Context
	cancel      context.CancelFunc
	mu          sync.Mutex
	calls, at   int
	beforeCheck bool
}

func (c *abandonAt) Err() error {
	c.mu.Lock()
	c.calls++
	n := c.calls
	c.mu.Unlock()
	if n == c.at && c.beforeCheck {
		c.cancel()
	}
	err := c.Context.Err()
	if n == c.at && !c.beforeCheck {
		c.cancel()
	}
	return err
}

// The final cancellation check in Applied is the Store's linearization point
// for abandonment. Before it, the batch stays unresolved and the Store stays
// isolated until close. After it, the verdict is settled under the gate lock
// and Applied must report it with a nil error, even though the caller's
// context is canceled by the time Applied returns.
func TestVerificationCancellationPoint(t *testing.T) {
	for _, beforeCheck := range []bool{true, false} {
		for _, present := range []bool{true, false} {
			s, path := testGate(t)
			h, err := s.Writer()
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			at := time.Unix(10000, 0).UTC()
			event := Event{Start: at, End: at.Add(time.Second), App: "Editor", State: Active}
			batch, err := s.normalize([]Event{event})
			if err != nil {
				t.Fatal(err)
			}
			g := s.gate
			if _, err := g.enter(ctx, "write", h); err != nil {
				t.Fatal(err)
			}
			if present {
				if err := record.Write(ctx, g.db, batch); err != nil {
					g.leave(unchanged, false)
					t.Fatal(err)
				}
			}
			h.unknown = &batch
			g.leaveWrite(Attempt{Outcome: CommitUnknown, Stage: StageCommit})
			if err := h.Reconnect(ctx); err != nil {
				t.Fatal(err)
			}
			requireHidden(t, s, at)
			parent, cancel := context.WithCancel(ctx)
			// Err is consulted once on admission and once after the read.
			call := &abandonAt{Context: parent, cancel: cancel, at: 2, beforeCheck: beforeCheck}
			ok, err := h.Applied(call, event)
			if call.calls != 2 || parent.Err() == nil {
				t.Fatal("cancellation point moved", call.calls)
			}
			want := 0
			if present {
				want = 1
			}
			if beforeCheck {
				if ok || err != ErrBusy {
					t.Fatal("verdict after abandonment", ok, err)
				}
				requireHidden(t, s, at)
				h.Release()
				requireHidden(t, s, at)
				if next, err := s.Writer(); next != nil || err != ErrUntrusted {
					t.Fatal("new lease bypassed verification", err)
				}
			} else {
				if err != nil || ok != present {
					t.Fatal("settled verdict not reported", ok, err)
				}
				if d, v, err := s.ReadDayVersioned(ctx, at); err != nil || v != uint64(want) || d.Unified.TotalSeconds != int64(want) {
					t.Fatal("visible result", v, err)
				}
				h.Release()
				next, err := s.Writer()
				if err != nil {
					t.Fatal("settled Store refused a new lease", err)
				}
				next.Release()
			}
			if err := s.CloseContext(ctx); err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(path, Rules{Apps: map[string]Rule{"Editor": {}}})
			if err != nil {
				t.Fatal(err)
			}
			if d, v, err := reopened.ReadDayVersioned(ctx, at); err != nil || v != 0 || d.Unified.TotalSeconds != int64(want) {
				t.Fatal("reopened", v, err)
			}
			if next, err := reopened.Writer(); err != nil {
				t.Fatal("reopened Store refused a lease", err)
			} else {
				next.Release()
			}
			if err := reopened.CloseContext(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
}
