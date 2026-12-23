// Package span defines normalized, half-open observations in Unix seconds.
package span

import (
	"errors"
	"slices"
	"time"
)

// MaxEvent limits one observation. Query windows may span several days.
const MaxEvent = 24 * time.Hour

type Range struct{ Start, End int64 }

func (r Range) Valid() bool { return r.Start < r.End }

func (r Range) validObservation() bool {
	return r.Valid() && uint64(r.End)-uint64(r.Start) <= uint64(MaxEvent/time.Second)
}

type Kind uint8

const (
	Active Kind = iota + 1
	Video
	Idle
	Silent
	Stop
)

type StopCause uint8

const (
	Paused StopCause = iota + 1
	Excluded
	Sleeping
	Locked
	Unknown
	LegacyStop
)

// StopCauses returns the accepted causes. Positions have no meaning for
// priority, public reasons or storage codes.
func StopCauses() []StopCause {
	return []StopCause{Paused, Excluded, Sleeping, Locked, Unknown, LegacyStop}
}

type Category string

const (
	Other         Category = "other"
	Work          Category = "work"
	Study         Category = "study"
	Communication Category = "communication"
	Entertainment Category = "entertainment"
)

// Categories returns the complete vocabulary for normalized foreground data.
func Categories() []Category {
	return []Category{Other, Work, Study, Communication, Entertainment}
}

func (c Category) Valid() bool { return slices.Contains(Categories(), c) }

type Identity struct {
	App, Domain string
	Category    Category
}

// Only foreground observations can carry identity. Only stops have a cause.
// The zero value is invalid. Accessors return copies.
type Span struct {
	bounds Range
	kind   Kind
	cause  StopCause
	id     Identity
}

var ErrInvalid = errors.New("invalid observation")

func Foreground(r Range, k Kind, id Identity) (Span, error) {
	if !r.validObservation() || (k != Active && k != Video && k != Idle) || !ValidName(id.App) {
		return Span{}, ErrInvalid
	}
	if !id.Category.Valid() {
		return Span{}, ErrInvalid
	}
	if host, ok := Hostname(id.Domain); !ok || host != id.Domain {
		return Span{}, ErrInvalid
	}
	return Span{bounds: r, kind: k, id: id}, nil
}

func Background(r Range) (Span, error) {
	if !r.validObservation() {
		return Span{}, ErrInvalid
	}
	return Span{bounds: r, kind: Silent}, nil
}

func Stopped(r Range, c StopCause) (Span, error) {
	if !r.validObservation() || !slices.Contains(StopCauses(), c) {
		return Span{}, ErrInvalid
	}
	return Span{bounds: r, kind: Stop, cause: c}, nil
}

func (s Span) Range() Range { return s.bounds }

func (s Span) Kind() Kind { return s.kind }

func (s Span) Cause() StopCause { return s.cause }

func (s Span) Identity() Identity { return s.id }

// Clip preserves all facts and never extends the source observation.
func (s Span) Clip(r Range) (Span, bool) {
	s.bounds.Start = max(r.Start, s.bounds.Start)
	s.bounds.End = min(r.End, s.bounds.End)
	if !s.bounds.Valid() {
		return Span{}, false
	}
	return s, true
}
