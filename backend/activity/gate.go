package activity

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"time"

	"ohmytai/backend/activity/correction"
	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
	"ohmytai/backend/activity/internal/sqlitestore"
)

var (
	ErrBusy        = errors.New("activity: local database busy")
	ErrClosed      = errors.New("activity: store closed")
	ErrUntrusted   = errors.New("activity: connection state unproven")
	ErrCloseFailed = errors.New("activity: close not proven")
)

// Activity contains no paths or observation data. Since is the monotonic
// start of the operation inside the gate, excluding its queue time.
type Activity struct {
	Op                                    string
	Since                                 time.Time
	WritersWaiting, ReadersWaiting, InUse int
	Generation, DataVersion               uint64
}

// gate is the storage boundary. No report computation, SQLite operation or
// wait for a connection may hold mu. In particular a slow reader cannot
// prevent the host from observing a stall or the collector from stopping.
type gate struct {
	mu               sync.Mutex
	db               *sqlitestore.DB
	changed          chan struct{}
	writers, readers list.List
	active           Activity
	writer           *WriteHandle
	untrusted        bool
	unresolved       bool // a fresh connection can still contain an unverified commit
	closing          chan struct{}
	closeErr         error
	legacyClose      bool
	overlay          correction.Overlay // what reads lay over the record
}

func newGate(db *sqlitestore.DB) *gate {
	return &gate{db: db, changed: make(chan struct{}), active: Activity{Generation: 1}}
}

func (s *Store) Activity() Activity {
	g := s.gate
	g.mu.Lock()
	a, db := g.active, g.db
	a.WritersWaiting, a.ReadersWaiting = g.writers.Len(), g.readers.Len()
	g.mu.Unlock()
	if db != nil {
		a.InUse = db.InUse()
	}
	return a
}

func (g *gate) signal() {
	close(g.changed)
	g.changed = make(chan struct{})
}

// Correct sets the corrections that every read of counted time lays over the
// record from now on: days, their totals and the totals of all history. The
// record itself, and DayDetails, which recording goes on from, are not
// touched. It returns the data version that reads have them from.
func (s *Store) Correct(o correction.Overlay) uint64 {
	g := s.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	g.overlay = o
	g.active.DataVersion++
	return g.active.DataVersion
}

// shown is the data version and the corrections that go with it, together.
func (g *gate) shown() (uint64, correction.Overlay) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active.DataVersion, g.overlay
}

// WriteHandle is the exclusive writer lease. The owner must serialize its
// operations and release the handle after the last attempt has settled.
type WriteHandle struct {
	store      *Store
	generation uint64
	unknown    *[]span.Span // immutable normalized batch owned by this lease
	tentative  []span.Span  // winning rows awaiting verification
}

func (s *Store) Writer() (*WriteHandle, error) {
	g := s.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closing != nil {
		return nil, ErrClosed
	}
	if g.writer != nil || g.active.Op == "write" || g.writers.Len() != 0 {
		return nil, ErrBusy
	}
	if g.unresolved {
		// The previous owner left without resolving its batch. Only closing
		// and reopening the store can establish a new version baseline.
		return nil, ErrUntrusted
	}
	h := &WriteHandle{store: s, generation: g.active.Generation}
	g.writer = h
	return h, nil
}

func (h *WriteHandle) Release() {
	g := h.store.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.writer == h {
		h.unknown, h.tentative = nil, nil
		g.writer = nil
		g.signal()
	}
}

func (g *gate) enter(ctx context.Context, op string, h *WriteHandle) (uint64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	gen := g.active.Generation
	q := &g.writers
	if op == "read" {
		q = &g.readers
	}
	ticket := q.PushBack(nil)
	defer func() {
		q.Remove(ticket)
		if g.active.Op == "" {
			g.signal()
		}
	}()
	for {
		if gen != g.active.Generation || h != nil && (h != g.writer || h.generation != gen) {
			return 0, ErrClosed
		}
		if g.closing != nil {
			// Existing clients of Close historically receive ErrStorage.
			if h == nil && g.legacyClose {
				return 0, ErrStorage
			}
			return 0, ErrClosed
		}
		// Never queue a report behind an unresolved outcome. The writer
		// must be able to reconnect and retry verification during backoff.
		if op != "reconnect" && (g.untrusted || g.unresolved && op != "verify") {
			if h != nil {
				return 0, ErrUntrusted
			}
			return 0, ErrBusy
		}
		if op == "write" && h == nil && g.writer != nil {
			return 0, ErrBusy
		}
		if ctx.Err() != nil {
			return 0, ErrBusy
		}
		if g.active.Op == "" && ticket == q.Front() && (op != "read" || g.writers.Len() == 0) {
			g.active.Op, g.active.Since = op, time.Now()
			return g.active.DataVersion, nil
		}
		wait := g.changed
		g.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-wait:
		}
		g.mu.Lock()
	}
}

type visibility uint8

const (
	unchanged visibility = iota // includes reconnect and failed verification
	unresolved
	verifiedAbsent
	published
)

func (g *gate) leaveWrite(a Attempt) {
	change := unchanged
	switch a.Outcome {
	case CommitUnknown:
		change = unresolved
	case Committed:
		change = published
	}
	g.leave(change, a.Trusted)
}

// Settle visibility and version together, before the next admission.
func (g *gate) leave(change visibility, trusted bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch change {
	case unresolved:
		g.unresolved = true
	case verifiedAbsent:
		g.unresolved = false
	case published:
		g.unresolved = false
		g.active.DataVersion++
	}
	g.untrusted = change == unresolved || !trusted || g.db == nil || !g.db.Trusted()
	g.active.Op, g.active.Since = "", time.Time{}
	g.signal()
}

// Keep the gate only until the SELECT and its rows are closed. The caller
// owns those rows and can resolve idle periods and rankings independently.
type versionedReader struct {
	g       *gate
	version uint64
	overlay correction.Overlay // as of version
}

func (r *versionedReader) Intersect(ctx context.Context, bounds span.Range) ([]span.Span, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := r.g.enter(ctx, "read", nil); err != nil {
		return nil, err
	}
	defer r.g.leave(unchanged, true)
	r.version, r.overlay = r.g.shown()
	// An interrupt during the first SQLite step can make the pinned driver
	// invalidate a file connection. Once admitted, let the read settle and
	// close its rows before honoring cancellation. Never publish a late result.
	rows, err := r.g.db.Intersect(context.Background(), bounds)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return rows, err
}
func (g *gate) Intersect(ctx context.Context, bounds span.Range) ([]span.Span, error) {
	return (&versionedReader{g: g}).Intersect(ctx, bounds)
}
func (g *gate) Update(ctx context.Context, edit func(record.Editor) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := g.enter(ctx, "write", nil); err != nil {
		return err
	}
	a, err := g.db.Try(ctx, edit, false)
	g.leaveWrite(a)
	return err
}
func (g *gate) Close() error { return g.close(context.Background(), true) }

// CloseContext waits for the writer's release before initiating final close.
// A timeout while the writer owns its lease has no side effects. Once begun,
// one closer completes even if all callers have stopped waiting.
func (s *Store) CloseContext(ctx context.Context) error { return s.gate.close(ctx, false) }
func (g *gate) close(ctx context.Context, legacy bool) error {
	g.mu.Lock()
	for g.writer != nil {
		wait := g.changed
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return ErrBusy
		case <-wait:
		}
		g.mu.Lock()
		if ctx.Err() != nil {
			g.mu.Unlock()
			return ErrBusy
		}
	}
	if g.closing == nil {
		g.closing = make(chan struct{})
		g.legacyClose = legacy
		g.signal()
		go g.finishClose()
	}
	done := g.closing
	g.mu.Unlock()
	select {
	case <-done:
		return g.closeErr
	default:
	}
	select {
	case <-done:
		return g.closeErr
	case <-ctx.Done():
		return ErrBusy
	}
}

func (g *gate) finishClose() {
	g.mu.Lock()
	for g.active.Op != "" {
		wait := g.changed
		g.mu.Unlock()
		<-wait
		g.mu.Lock()
	}
	db := g.db
	g.mu.Unlock()
	if db != nil && db.Close() != nil {
		g.closeErr = ErrCloseFailed
	}
	close(g.closing)
}
