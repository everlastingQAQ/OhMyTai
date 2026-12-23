package recording

import (
	"context"
	"time"

	"ohmytai/backend/activity"
)

type Handle interface {
	History
	Record(context.Context, ...activity.Event) (activity.Attempt, error)
	Reconnect(context.Context) error
	Applied(context.Context, ...activity.Event) (bool, error)
}

// The queue owns the seconds even while a call is blocked. Begin and
// Resolve linearize abandonment against an attempt and its actual outcome.
type Ownership interface {
	Begin() bool
	Resolve(activity.Outcome, string) bool
	Status(state, class string)
}

type Saver struct {
	Handle     Handle
	Owner      Ownership
	Retry      <-chan struct{}
	recoveries []time.Time
}

func permanent(err error) string {
	switch err {
	case activity.ErrCloseFailed:
		return "close_failed"
	case activity.ErrReplaced:
		return "replaced"
	case activity.ErrRecoveryNeeded:
		return "recovery_needed"
	case activity.ErrIncompatible, activity.ErrClosed, activity.ErrEvent, activity.ErrPermanent:
		return "permanent"
	}
	return ""
}

// Lock contention never spends this allowance. Limit other reconnects
// across all batches, including reconnects that themselves fail.
func (s *Saver) allow(now time.Time) bool {
	for len(s.recoveries) > 0 && now.Sub(s.recoveries[0]) >= 10*time.Minute {
		s.recoveries = s.recoveries[1:]
	}
	if len(s.recoveries) >= 3 {
		return false
	}
	s.recoveries = append(s.recoveries, now)
	return true
}

// Classify before handing ownership back. Abandon can suppress retries,
// but it cannot erase a late failure from the session's exit record.
func attemptClass(a activity.Attempt, err error) string {
	if a.Outcome == activity.Committed {
		return ""
	}
	if class := permanent(err); class != "" {
		return class
	}
	switch {
	case a.Permanent():
		return "permanent"
	case a.Outcome == activity.CommitUnknown:
		return "unknown"
	case a.Busy() || err == activity.ErrBusy:
		return "busy"
	case err == activity.ErrFull:
		return "full"
	case err == activity.ErrUntrusted:
		return "untrusted"
	default:
		return "io"
	}
}

func (s *Saver) fail(class string) error {
	s.Owner.Status("failed", class)
	return ErrWrite
}

type backoff struct{ regular, locked time.Duration }

func (b *backoff) next(locked bool) time.Duration {
	if locked {
		b.locked = min(30*time.Second, max(time.Second, b.locked*2))
		return b.locked
	}
	b.regular = min(5*time.Second, max(100*time.Millisecond, b.regular*2))
	return b.regular
}

func (s *Saver) wait(ctx context.Context, b *backoff, locked bool) error {
	t := time.NewTimer(b.next(locked))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.Retry:
		*b = backoff{}
	case <-t.C:
	}
	return nil
}

// The context belongs to explicit abandonment. Neither source cancellation
// nor a StopContext timeout is allowed to cancel recovery.
func (s *Saver) reconnect(ctx context.Context, b *backoff, busy bool) error {
	for ctx.Err() == nil {
		if !busy && !s.allow(time.Now()) {
			return s.fail("untrusted")
		}
		call, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := s.Handle.Reconnect(call)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			return nil
		}
		if class := permanent(err); class != "" {
			return s.fail(class)
		}
		busy = err == activity.ErrBusy
		if err = s.wait(ctx, b, busy); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// Reads may retry the same read. A busy verification must never turn into
// a direct rewrite of the batch whose outcome is still unknown.
func (s *Saver) read(ctx context.Context, verify bool, read func(context.Context) error) error {
	var delay backoff
	for ctx.Err() == nil {
		call, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := read(call)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			return nil
		}
		if class := permanent(err); class != "" {
			return s.fail(class)
		}
		if err == activity.ErrBusy {
			if !verify {
				s.Owner.Status("retrying", "busy")
			}
		} else {
			s.Owner.Status("verifying", "untrusted")
			if err = s.reconnect(ctx, &delay, false); err != nil {
				return err
			}
			if !verify {
				s.Owner.Status("retrying", "untrusted")
			}
		}
		if err = s.wait(ctx, &delay, false); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (s *Saver) DayDetails(ctx context.Context, date time.Time) (out []activity.Detail, err error) {
	err = s.read(ctx, false, func(call context.Context) error {
		var e error
		out, e = s.Handle.DayDetails(call, date)
		return e
	})
	if err == nil {
		s.Owner.Status("", "")
	}
	return
}

// verify brackets every Applied call like an issued write. A nil error from
// Applied means the Store has already settled the batch under its gate lock:
// the version is published or the old view restored, and isolation is lifted.
// That verdict is irrevocable, so it is reported even if Abandon arrived after
// the call began. Any other result leaves the Store isolated, and the batch is
// handed back as still unknown. Abandon before Begin skips the verification.
func (s *Saver) verify(ctx context.Context, batch Batch) (applied, settled bool, err error) {
	err = s.read(ctx, true, func(call context.Context) error {
		if !s.Owner.Begin() {
			return context.Canceled
		}
		var e error
		applied, e = s.Handle.Applied(call, batch...)
		if settled = e == nil; !settled {
			s.Owner.Resolve(activity.CommitUnknown, "")
		}
		return e
	})
	return applied, settled, err
}

// Save owns exactly one frozen batch until confirmation, abandonment or a
// terminal fault. No later batch can start a transaction during verification.
func (s *Saver) Save(ctx context.Context, batch Batch) error {
	var delay backoff
	var consecutive int
	for ctx.Err() == nil {
		if !s.Owner.Begin() {
			return context.Canceled
		}
		call, cancel := context.WithTimeout(ctx, 10*time.Second)
		a, err := s.Handle.Record(call, batch...)
		cancel()
		class := attemptClass(a, err)
		if !s.Owner.Resolve(a.Outcome, class) {
			return context.Canceled
		}
		if a.Outcome == activity.Committed {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if a.Permanent() || permanent(err) != "" {
			return s.fail(class)
		}

		busy := a.Busy() || err == activity.ErrBusy
		unknown := a.Outcome == activity.CommitUnknown
		reconnect := !a.Trusted || unknown || a.Outcome == activity.RollbackFailed
		if !reconnect && class == "io" {
			consecutive++
			if consecutive > 3 {
				reconnect = true
			}
		} else {
			consecutive = 0
		}
		verifying := unknown || reconnect && !busy
		if verifying {
			s.Owner.Status("verifying", class)
		} else {
			s.Owner.Status("retrying", class)
		}
		if reconnect {
			if err = s.reconnect(ctx, &delay, busy); err != nil {
				return err
			}
			consecutive = 0
		}
		if unknown {
			var applied, settled bool
			if applied, settled, err = s.verify(ctx, batch); !settled {
				return err
			}
			if applied {
				if !s.Owner.Resolve(activity.Committed, "") {
					return context.Canceled
				}
				return nil
			}
			if !s.Owner.Resolve(activity.NotStarted, "") {
				return context.Canceled
			}
		}
		if verifying {
			// Verification or retirement is complete. The remaining wait
			// is for a new attempt on a known-unapplied batch.
			s.Owner.Status("retrying", class)
		}
		if err = s.wait(ctx, &delay, reconnect && busy); err != nil {
			return err
		}
	}
	return ctx.Err()
}
