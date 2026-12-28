package activity

import (
	"context"
	"errors"
	"sync"

	"ohmytai/backend/activity/internal/daily"
	"ohmytai/backend/activity/internal/policy"
	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
	"ohmytai/backend/activity/internal/sqlitestore"
)

type storage interface {
	daily.Reader
	record.Atomic
	Close() error
}

// Store is a single-device SQLite timeline. Its rows are disjoint and contain
// only the winning observation for any given second.
type Store struct {
	db   storage
	gate *gate
	// Appends cannot change earlier decisions, including batches in retry.
	catalogMu   sync.RWMutex
	firstUse    map[string]func(string)
	catalog     policy.Catalog
	fingerprint [32]byte
}

var ErrStorage = errors.New("activity: local database operation failed")

// Open accepts a trusted, exclusively owned local file or ":memory:". WAL
// mode and outstanding journals are rejected without opening SQLite. An exact
// e4a31c9 test database is upgraded transactionally. Close before reopening.
func Open(path string, rules Rules) (*Store, error) {
	c, err := policy.Compile(internalRules(rules.Apps), internalRules(rules.Domains))
	if err != nil {
		return nil, ErrRules
	}
	db, err := sqlitestore.Open(path)
	if err != nil {
		return nil, publicError(err)
	}
	g := newGate(db)
	return &Store{db: g, gate: g, catalog: c, fingerprint: c.Fingerprint()}, nil
}

func (s *Store) Close() error {
	return publicError(s.db.Close())
}

// ErrIncompatible marks an unsupported schema, file type, journal state or row.
var ErrIncompatible = errors.New("activity: incompatible local database")

func publicError(err error) error {
	switch err {
	case sqlitestore.ErrRecoveryNeeded:
		return ErrRecoveryNeeded
	case sqlitestore.ErrReplaced:
		return ErrReplaced
	case sqlitestore.ErrBusy:
		return ErrBusy
	case sqlitestore.ErrFull:
		return ErrFull
	case sqlitestore.ErrPermanent:
		return ErrPermanent
	case sqlitestore.ErrNewer:
		return ErrNewer
	case sqlitestore.ErrCloseFailed, ErrCloseFailed:
		return ErrCloseFailed
	case sqlitestore.ErrUntrusted, ErrUntrusted:
		return ErrUntrusted
	case nil, ErrBusy, ErrClosed, context.Canceled, context.DeadlineExceeded:
		return err
	case daily.ErrView:
		return ErrView
	case record.ErrInvalidHistory, sqlitestore.ErrIncompatible:
		return ErrIncompatible
	default:
		return ErrStorage
	}
}

// Record validates the batch before writing it atomically. Only the final
// winning pieces are inserted, including any surviving parts of older rows.
func (s *Store) Record(ctx context.Context, events ...Event) error {
	batch, err := s.normalize(events)
	if err != nil {
		return err
	}
	return publicError(record.Write(ctx, s.db, batch))
}
func (s *Store) normalize(events []Event) ([]span.Span, error) {
	inputs := make([]policy.Input, len(events))
	for i, e := range events {
		inputs[i] = policy.Input{Start: e.Start, End: e.End, App: e.App, Domain: e.Domain, State: policy.State(e.State)}
	}
	s.catalogMu.RLock()
	batch, err := s.catalog.NormalizeBatch(inputs)
	s.catalogMu.RUnlock()
	if err != nil {
		return nil, ErrEvent
	}
	return batch, nil
}
