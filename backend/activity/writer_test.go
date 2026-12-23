package activity

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"testing"
	"time"
)

func TestWriterAttempts(t *testing.T) {
	ctx := t.Context()
	s, path := testGate(t)
	defer s.Close()
	h, err := s.Writer()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	at := time.Unix(10000, 0).UTC()
	e := Event{Start: at, End: at.Add(time.Second), App: "Editor", State: Active}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if a, err := h.Record(stopped, e); err != ErrBusy || a.Outcome != NotStarted || a.Stage != StageGate {
		t.Fatal(a, err)
	}
	if yes, err := h.Applied(ctx, e); err != nil || yes {
		t.Fatal(yes, err)
	}
	if a, err := h.Record(ctx, e); err != nil || a.Outcome != Committed || a.Stage != StageCommit || !a.Trusted {
		t.Fatal(a, err)
	}
	if yes, err := h.Applied(ctx, e); err != nil || !yes {
		t.Fatal(yes, err)
	}
	if v := s.Activity().DataVersion; v != 2 {
		t.Fatal(v)
	}
	// The same timestamp alone does not establish that this batch won.
	e.State = Paused
	if yes, err := h.Applied(ctx, e); err != nil || yes {
		t.Fatal(yes, err)
	}
	if _, err := h.DayDetails(ctx, at); err != nil {
		t.Fatal(err)
	}
	ext, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ext.Close()
	if _, err = ext.Exec("PRAGMA user_version=2"); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := h.Record(ctx, e)
	if err != ErrIncompatible || a.Stage != StageStatement || a.Outcome != CleanRollback {
		t.Fatal(a, err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatal("modified future version", err)
	}
}

func TestLockStage(t *testing.T) {
	for _, shared := range []bool{false, true} {
		s, path := testGate(t)
		ext, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		ext.SetMaxOpenConns(1)
		lock := "BEGIN IMMEDIATE"
		if shared {
			lock = "BEGIN; SELECT * FROM spans"
		}
		if _, err = ext.Exec(lock); err != nil {
			t.Fatal(err)
		}
		h, err := s.Writer()
		if err != nil {
			t.Fatal(err)
		}
		at := time.Unix(10000, 0).UTC()
		a, err := h.Record(t.Context(), Event{Start: at, End: at.Add(time.Second), App: "Editor", State: Active})
		t.Log("shared", shared, a, err)
		if err != ErrBusy || !a.Busy() || a.Trusted == shared {
			t.Fatal(a, err)
		}
		if shared {
			if a.Outcome != RollbackFailed || a.Stage != StageCommit {
				t.Fatal(a)
			}
			if _, err = s.ReadDay(t.Context(), at); err != ErrBusy {
				t.Fatal("untrusted read", err)
			}
		} else if a.Outcome != CleanRollback || a.Stage != StageStatement {
			t.Fatal(a)
		}
		if _, err = ext.Exec("ROLLBACK"); err != nil {
			t.Fatal(err)
		}
		if err = ext.Close(); err != nil {
			t.Fatal(err)
		}
		h.Release()
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReconnectGeneration(t *testing.T) {
	s, _ := testGate(t)
	h, err := s.Writer()
	if err != nil {
		t.Fatal(err)
	}
	old := *h
	ctx := t.Context()
	if err = h.Reconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if s.Activity().Generation != 2 {
		t.Fatal(s.Activity())
	}
	if _, err := old.Record(ctx); err != ErrClosed {
		t.Fatal(err)
	}
	if _, err := old.DayDetails(ctx, time.Now()); err != ErrClosed {
		t.Fatal(err)
	}
	if _, err := old.Applied(ctx); err != ErrClosed {
		t.Fatal(err)
	}
	if err = old.Reconnect(ctx); err != ErrClosed {
		t.Fatal(err)
	}
	if _, err = h.Record(ctx); err != nil {
		t.Fatal(err)
	}
	h.Release()
	if err = s.CloseContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err = h.Reconnect(ctx); err != ErrClosed {
		t.Fatal(err)
	}
}

func TestCanceledReportDoesNotInterruptSharedConnection(t *testing.T) {
	s, path := testGate(t)
	defer s.Close()
	other, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	if _, err := other.Exec("BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	at := time.Unix(10000, 0).UTC()
	go func() {
		_, err := s.ReadDay(ctx, at)
		result <- err
	}()
	deadline := time.Now().Add(time.Second)
	for s.Activity().InUse == 0 {
		if time.Now().After(deadline) {
			t.Fatal("read did not enter SQLite")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case err := <-result:
		t.Fatal("interrupted admitted query", err)
	case <-time.After(25 * time.Millisecond):
	}
	if _, err = other.Exec("ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != context.Canceled {
		t.Fatal(err)
	}
	if err := s.Record(t.Context(), Event{Start: at, End: at.Add(time.Second), App: "Editor", State: Active}); err != nil {
		t.Fatal("connection discarded", err)
	}
	if a := s.Activity(); a.Generation != 1 || a.InUse != 0 || a.DataVersion != 1 {
		t.Fatal(a)
	}
}
