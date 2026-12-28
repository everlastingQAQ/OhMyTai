// Package native defines process-local values shared by desktop probes.
// Nothing here belongs in storage, logs, UI payloads or error strings.
package native

import (
	"time"

	"ohmytai/backend/collector/observe"
)

// Foreground is borrowed only for the duration of a host lookup. Image is
// a zero-terminated UTF-16 buffer, cleared by the caller. Never retain it or
// the handle. Only the resulting registered key travels to observe.
type Foreground struct {
	Key
	Handle     uintptr
	Executable string
	Image      []uint16
}
type Lookup func(Foreground) string

// Program puts a foreground to the host and returns its program, or nil when it
// is not eligible. The parts are arguments so that none can be left out: the
// executable name goes both to the host and, without media source IDs, into the
// program, where it is all the player signal has to go on.
func (l Lookup) Program(key Key, handle uintptr, executable string, image []uint16) *Program {
	app := l(Foreground{Key: key, Handle: handle, Executable: executable, Image: image})
	if app == "" {
		return nil
	}
	return &Program{Executable: executable, App: app}
}

// Program maps a trusted executable basename to a registered display name.
// MediaIDs are exact GSMTC source IDs. Without them a configured program has
// no video; a program resolved by identity uses the player signal instead.
// Browser must be set for every browser in the allowlist.
type Program struct {
	Executable, App string
	Browser         bool
	MediaIDs        []string
	Site            *Profile
}

// Profile describes a host-verified UI Automation layout for a specific
// browser build. Each path is a sequence of unique, visible direct children.
// Normal and Private end at mutually exclusive browser toolbar markers.
// Content ends at the browser's top-level document container.
type Profile struct {
	Normal, Private, Content []Step
}
type Step struct {
	Type      int32
	Class, ID string
}

type Key struct {
	HWND     uintptr
	PID      uint32
	Born     uint64
	Revision uint64
}

type Target struct {
	Key
	Fullscreen bool
	Program    *Program
}

type Frame struct {
	Gate   observe.Gate
	Sample observe.Sample
	Target Target
}

// Job lifetime is bounded by one foreground observation.
type Job struct {
	Target
	At      time.Time
	Gate    observe.Gate
	Current func(Key) bool
}

type Site struct {
	Mode   observe.Mode
	Domain string
}
