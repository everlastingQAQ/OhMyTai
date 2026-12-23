package activity

import (
	"database/sql"
	"testing"
	"time"

	"ohmytai/backend/activity/internal/record"
)

func requireHidden(t *testing.T, s *Store, at time.Time) {
	t.Helper()
	ctx := t.Context()
	if _, err := s.Day(ctx, at, Unified); err != ErrBusy {
		t.Fatal("Day", err)
	}
	if _, err := s.DayDetails(ctx, at); err != ErrBusy {
		t.Fatal("DayDetails", err)
	}
	if _, err := s.ReadDay(ctx, at); err != ErrBusy {
		t.Fatal("ReadDay", err)
	}
	if d, v, err := s.ReadDayVersioned(ctx, at); err != ErrBusy || v != 0 || d.Unified.Date != "" {
		t.Fatal("ReadDayVersioned", err, v)
	}
	if err := s.Record(ctx); err != ErrBusy {
		t.Fatal("direct write", err)
	}
	if a := s.Activity(); a.DataVersion != 0 || a.ReadersWaiting != 0 || a.InUse != 0 {
		t.Fatal("unverified change became visible", a)
	}
}

// Model the two possible outcomes at the gate boundary. The file, reconnect,
// verification read, lock conflict and versioned reads are real.
func TestUnresolvedVisibility(t *testing.T) {
	for _, mode := range []string{"present", "absent", "abandon", "failed"} {
		t.Run(mode, func(t *testing.T) {
			s, path := testGate(t)
			defer s.Close()
			h, err := s.Writer()
			if err != nil {
				t.Fatal(err)
			}
			defer h.Release()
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
			if mode != "absent" {
				if err := record.Write(ctx, g.db, batch); err != nil {
					g.leave(unchanged, false)
					t.Fatal(err)
				}
			}
			// A reader already waiting for the write must see the barrier too.
			queued := make(chan error, 1)
			go func() {
				_, err := s.ReadDay(ctx, at)
				queued <- err
			}()
			deadline := time.Now().Add(time.Second)
			for s.Activity().ReadersWaiting == 0 {
				if time.Now().After(deadline) {
					g.leave(unchanged, false)
					t.Fatal("report did not queue")
				}
				time.Sleep(time.Millisecond)
			}
			h.unknown = &batch
			g.leaveWrite(Attempt{Outcome: CommitUnknown, Stage: StageCommit})
			if err := <-queued; err != ErrBusy {
				t.Fatal("queued read", err)
			}
			requireHidden(t, s, at)
			if _, err := h.Applied(ctx, event); err != ErrUntrusted {
				t.Fatal("verified on old connection", err)
			}
			if err := h.Reconnect(ctx); err != nil {
				t.Fatal(err)
			}
			requireHidden(t, s, at)
			if _, err := h.Record(ctx, event); err != ErrUntrusted {
				t.Fatal("premature replay", err)
			}
			if _, err := h.DayDetails(ctx, at); err != ErrUntrusted {
				t.Fatal("premature high-water read", err)
			}
			if ok, err := h.Applied(ctx); err != ErrEvent || ok {
				t.Fatal("verified a different batch", err)
			}
			requireHidden(t, s, at)
			switch mode {
			case "present", "failed":
				other, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				defer other.Close()
				other.SetMaxOpenConns(1)
				conflict, want := "BEGIN EXCLUSIVE", ErrBusy
				if mode == "failed" {
					conflict, want = "PRAGMA user_version=2", ErrIncompatible
				}
				if _, err = other.Exec(conflict); err != nil {
					t.Fatal(err)
				}
				if ok, err := h.Applied(ctx, event); err != want || ok {
					t.Fatal("invalid verification", ok, err)
				}
				if err := other.Close(); err != nil {
					t.Fatal(err)
				}
				requireHidden(t, s, at)
			}
			if mode == "abandon" || mode == "failed" {
				h.Release()
				requireHidden(t, s, at)
				if next, err := s.Writer(); next != nil || err != ErrUntrusted {
					t.Fatal("new lease bypassed verification", err)
				}
				if err := s.CloseContext(ctx); err != nil {
					t.Fatal(err)
				}
				if _, err := s.ReadDay(ctx, at); err != ErrClosed {
					t.Fatal("read after close", err)
				}
				return
			}
			if err := h.Reconnect(ctx); err != nil {
				t.Fatal(err)
			}
			requireHidden(t, s, at)
			if ok, err := h.Applied(ctx, event); err != nil || ok != (mode == "present") {
				t.Fatal("verification", ok, err)
			}
			if mode == "absent" {
				if d, v, err := s.ReadDayVersioned(ctx, at); err != nil || v != 0 || d.Unified.TotalSeconds != 0 {
					t.Fatal("old view changed", v, err)
				}
				if a, err := h.Record(ctx, event); err != nil || a.Outcome != Committed {
					t.Fatal("replay", a, err)
				}
			}
			if d, v, err := s.ReadDayVersioned(ctx, at); err != nil || v != 1 || d.Unified.TotalSeconds != 1 {
				t.Fatal("expected one published second", v, err)
			}
		})
	}
}
