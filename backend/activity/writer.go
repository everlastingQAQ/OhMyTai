package activity

import (
	"context"
	"errors"
	"slices"
	"time"

	"ohmytai/backend/activity/internal/daily"
	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
	"ohmytai/backend/activity/internal/sqlitestore"
)

var (
	ErrRecoveryNeeded = errors.New("activity: recovery required")
	ErrReplaced       = errors.New("activity: database identity changed")
	ErrFull           = errors.New("activity: local disk full")
	ErrPermanent      = errors.New("activity: permanent storage failure")
)

type Outcome = sqlitestore.Outcome

const (
	NotStarted     = sqlitestore.NotStarted
	CleanRollback  = sqlitestore.CleanRollback
	RollbackFailed = sqlitestore.RollbackFailed
	CommitUnknown  = sqlitestore.CommitUnknown
	Committed      = sqlitestore.Committed
)

type Stage = sqlitestore.Stage

const (
	StageGate      = sqlitestore.Gate
	StageBegin     = sqlitestore.Begin
	StageStatement = sqlitestore.Statement
	StageCommit    = sqlitestore.Commit
)

type Attempt = sqlitestore.Attempt

// Record makes exactly one attempt. ctx limits admission only. In particular
// an error with CommitUnknown does not prove that the write was lost.
func (h *WriteHandle) Record(ctx context.Context, events ...Event) (Attempt, error) {
	g := h.store.gate
	batch, err := h.store.normalize(events)
	if err != nil {
		return Attempt{Stage: StageGate, Trusted: true}, err
	}
	if _, err = g.enter(ctx, "write", h); err != nil {
		return Attempt{Stage: StageGate, Trusted: err == ErrBusy}, err
	}
	txCtx := context.Background()
	var put []span.Span
	a, err := g.db.Try(txCtx, func(e record.Editor) error {
		c, err := record.Pending(txCtx, e, batch)
		if err != nil || c.Empty() {
			return err
		}
		put = c.Put
		return e.Replace(txCtx, c)
	}, false)
	if a.Outcome == CommitUnknown {
		h.unknown, h.tentative = &batch, put
	}
	g.leaveWrite(a)
	if a.Outcome == Committed {
		h.store.publishedApps(put)
	}
	return a, publicError(err)
}

// Applied verifies a frozen batch without executing any edits. The writer
// must pass the same batch until the unknown outcome is resolved. On error
// ordinary reads remain unavailable even after a successful reconnect.
func (h *WriteHandle) Applied(ctx context.Context, events ...Event) (bool, error) {
	g := h.store.gate
	batch, err := h.store.normalize(events)
	if err != nil {
		return false, err
	}
	if _, err = g.enter(ctx, "verify", h); err != nil {
		return false, err
	}
	if h.unknown != nil && !slices.Equal(*h.unknown, batch) {
		g.leave(unchanged, true)
		return false, ErrEvent
	}
	var applied bool
	txCtx := context.Background()
	a, err := g.db.Try(txCtx, func(e record.Editor) error {
		c, err := record.Pending(txCtx, e, batch)
		applied = c.Empty()
		return err
	}, true)
	if err == nil && ctx.Err() != nil {
		err = ErrBusy
	}
	change := unchanged
	if err == nil && a.Trusted {
		h.unknown = nil
		change = verifiedAbsent
		if applied {
			change = published
		}
	}
	g.leave(change, a.Trusted)
	if change == published {
		h.store.publishedApps(h.tentative)
	}
	if change != unchanged {
		h.tentative = nil
	}
	if a.Permanent() {
		return false, ErrPermanent
	}
	if !a.Trusted && publicError(err) != ErrIncompatible {
		return false, ErrUntrusted
	}
	return change == published, publicError(err)
}

// DayDetails gives the writer's high-water read the same priority as a write.
func (h *WriteHandle) DayDetails(ctx context.Context, date time.Time) ([]Detail, error) {
	g := h.store.gate
	if _, err := g.enter(ctx, "details", h); err != nil {
		return nil, err
	}
	day, err := daily.Load(context.Background(), g.db, date, daily.DefaultIdle)
	g.leave(unchanged, err == nil || err == sqlitestore.ErrBusy)
	if err != nil {
		return nil, publicError(err)
	}
	return publicDetails(day.Details()), nil
}

// Reconnect retires the current generation before inspecting any file.
// Keep the gate quarantined on failure, including a canceled handoff.
func (h *WriteHandle) Reconnect(ctx context.Context) error {
	s := h.store
	g := s.gate
	if _, err := g.enter(ctx, "reconnect", h); err != nil {
		return err
	}
	trusted := false
	defer func() { g.leave(unchanged, trusted) }()
	if g.closeErr != nil {
		return g.closeErr
	}
	if ctx.Err() != nil {
		return ErrBusy
	}
	if g.db.Close() != nil {
		g.closeErr = ErrCloseFailed
		return ErrCloseFailed
	}
	next, err := g.db.Reopen(ctx, func() bool {
		s.catalogMu.RLock()
		defer s.catalogMu.RUnlock()
		return s.catalog.Fingerprint() == s.fingerprint
	})
	if err != nil {
		if err == sqlitestore.ErrCloseFailed {
			g.closeErr = ErrCloseFailed
		}
		return publicError(err)
	}
	g.mu.Lock()
	g.db = next
	g.active.Generation++
	h.generation = g.active.Generation
	g.mu.Unlock()
	trusted = true
	return nil
}
