// Package observe defines the in-process boundary between a desktop source and
// the recorder. No foreground handle or system identifier crosses this boundary.
package observe

import (
	"context"
	"time"
)

type Mode uint8

const (
	Unverified Mode = iota
	Ordinary
	Private
)

// Sample is a point, never a duration. Tick is monotonic milliseconds since
// boot. Input is the last input timestamp in the low 32 bits of that clock.
// Invalid denotes failed input/session validation. Lost breaks continuity
// without erasing a known stop. Empty App denotes unknown foreground.
// Only an Ordinary browser may provide Domain. Private, unknown modes and
// inconsistent fields are anonymous, regardless of the Browser bit.
type Sample struct {
	At                              time.Time
	Tick                            uint64
	Input                           uint32
	Invalid, Lost, Locked, Sleeping bool

	App     string // only a previously registered display name
	Browser bool
	Mode    Mode
	Domain  string // only a locally reduced HTTP(S) hostname, only in Ordinary
	Video   bool   // one confirmed, matching playing session, regardless of sound
}

// Gate is valid for one uninterrupted period of collection or pause.
// Done closes on any transition and on exit. Discard work for a closed gate.
type Gate struct {
	Paused bool
	Done   <-chan struct{}
}

type Sink interface {
	Gate() Gate
	Submit(Gate, Sample) bool // false requests termination
}

// Source calls Submit serially with ordered, minimized observations. Run must honor cancellation,
// stop on Submit(false), and release all resources before returning.
type Source interface {
	Run(context.Context, Sink) error
}
