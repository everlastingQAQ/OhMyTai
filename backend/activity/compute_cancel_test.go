package activity

import (
	"context"
	"testing"
	"time"

	"ohmytai/backend/activity/internal/span"
)

// Force cancellation immediately after daily.Load's post-read check.
// No timing assumption about the duration of report computation is needed.
type cancelAfterRead struct {
	context.Context
	cancel context.CancelFunc
}

func (c cancelAfterRead) Err() error {
	defer c.cancel()
	return c.Context.Err()
}

type emptyRead struct{ storage }

func (emptyRead) Intersect(context.Context, span.Range) ([]span.Span, error) {
	return nil, nil
}

func TestCanceledDayComputation(t *testing.T) {
	db := &Store{db: emptyRead{}}
	at := time.Unix(10000, 0).UTC()
	request := func() context.Context {
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		return cancelAfterRead{ctx, cancel}
	}
	if r, err := db.Day(request(), at, Unified); err != context.Canceled || r.Date != "" {
		t.Fatal("late report", err)
	}
	if d, err := db.DayDetails(request(), at); err != context.Canceled || d != nil {
		t.Fatal("late details", err)
	}
	if s, err := db.ReadDay(request(), at); err != context.Canceled || s.Unified.Date != "" || s.Details != nil {
		t.Fatal("late snapshot", err)
	}
}
