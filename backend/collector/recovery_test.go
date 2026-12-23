package collector_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
)

// A different SQLite connection holds RESERVED throughout admission and
// StopContext. The source must be able to exceed the 32-group ingress.
func TestDrainAfterWriteConflict(t *testing.T) {
	for _, action := range []string{"retry", "abandon"} {
		t.Run(action, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "history.db")
			s := open(t, path, rules())
			lock, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			lock.SetMaxOpenConns(1)
			if _, err := lock.Exec("BEGIN IMMEDIATE"); err != nil {
				t.Fatal(err)
			}
			ready := make(chan observe.Sink, 1)
			h, err := collector.StartSource(t.Context(), s, source(func(ctx context.Context, sink observe.Sink) error {
				ready <- sink
				<-ctx.Done()
				return ctx.Err()
			}), false)
			if err != nil {
				t.Fatal(err)
			}
			sink := <-ready
			gate := sink.Gate()
			const count = 75
			for i := 0; i <= count; i++ {
				p := sample(start, i)
				p.Video = true
				if !sink.Submit(gate, p) {
					t.Fatalf("admission ended at %d", i)
				}
			}
			limit, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			for {
				state := h.WriteState()
				if state.PendingSeconds == count && state.State == "retrying" && state.Class == "busy" {
					break
				}
				select {
				case _, ok := <-h.WriteStateChanges():
					if !ok {
						t.Fatal("premature exit", state)
					}
				case <-limit.Done():
					t.Fatal("source or state updates blocked", state)
				}
			}
			short, stop := context.WithCancel(t.Context())
			stop()
			if h.StopContext(short) != context.Canceled || sink.Submit(gate, sample(start, count+1)) {
				t.Fatal("did not stop admission before drain")
			}
			if err := s.CloseContext(short); err != activity.ErrBusy {
				t.Fatal("writer lost ownership", err)
			}

			if action == "abandon" {
				h.Abandon()
				if err := h.WaitContext(limit); err != collector.ErrWrite {
					t.Fatal(err)
				}
				a := h.WriteState()
				if a.LostConfirmed != count || a.PendingSeconds+a.Unconfirmed+a.CommittedSeconds != 0 {
					t.Fatal(a)
				}
				if _, ok := <-h.Changes(); ok {
					t.Fatal("notified a discarded batch")
				}
				return
			}
			if _, err := lock.Exec("ROLLBACK"); err != nil {
				t.Fatal(err)
			}
			h.RetryNow()
			if err := h.WaitContext(limit); err != nil {
				t.Fatal(err)
			}
			a := h.WriteState()
			if a.CommittedSeconds != count || a.PendingSeconds+a.LostConfirmed+a.Unconfirmed != 0 || a.State != "ok" {
				t.Fatal(a)
			}
			if got := day(t, s, start).Unified.TotalSeconds; got != count {
				t.Fatal(got)
			}
			if c := <-h.Changes(); c.DataVersion != 5 || c.DataVersion != s.Activity().DataVersion {
				t.Fatal(c)
			}
		})
	}
}
