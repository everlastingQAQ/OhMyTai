package recording

import (
	"context"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/timeline"
)

type flaky struct{ attempts, failures int }

func (*flaky) DayDetails(context.Context, time.Time) ([]activity.Detail, error) { return nil, nil }
func (f *flaky) Record(_ context.Context, e ...activity.Event) error {
	f.attempts++
	if f.attempts <= f.failures {
		return activity.ErrStorage
	}
	return nil
}

func TestWriteRetryAndFailure(t *testing.T) {
	for _, failures := range []int{1, 3} {
		db := &flaky{failures: failures}
		n := 0
		w := Writer{Store: db, Notify: func(Change) { n++ }}
		if err := w.Add(t.Context(), timeline.Span{Start: 100, End: 101}); err != nil {
			t.Fatal(err)
		}
		err := w.Flush(t.Context())
		if err != ErrWrite || n != 0 || db.attempts != 1 {
			t.Fatal(err, n, db.attempts)
		}
		for range failures {
			err = w.Flush(t.Context())
		}
		if err != nil || n != 1 || db.attempts != failures+1 {
			t.Fatal(err, n, db.attempts)
		}
	}
}
