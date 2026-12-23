package recording

import (
	"context"
	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/timeline"
)

// Writer is the synchronous reference path for the batching contract.
type Writer struct {
	Batcher
	Store interface {
		History
		Record(context.Context, ...activity.Event) error
	}
	Notify func(Change)
}

func (w *Writer) Add(ctx context.Context, s timeline.Span) error {
	if w.Before(s) {
		if err := w.Flush(ctx); err != nil {
			return err
		}
	}
	if _, err := w.Admit(ctx, w.Store, s); err != nil {
		return err
	}
	if w.Due() {
		return w.Flush(ctx)
	}
	return nil
}
func (w *Writer) Flush(ctx context.Context) error {
	if len(w.batch) == 0 {
		return nil
	}
	if err := w.Store.Record(ctx, w.batch...); err != nil {
		return ErrWrite
	}
	if w.Notify != nil {
		w.Notify(w.batch.Change(0))
	}
	w.Freeze()
	return nil
}
