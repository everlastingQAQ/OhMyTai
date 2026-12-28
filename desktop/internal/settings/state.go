package settings

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"ohmytai/desktop/internal/strictjson"
)

// FaultCount groups anonymous collector faults for the entire process.
// Kinds and classes come from the backend, never from the observed input.
type FaultCount struct {
	Kind    string `json:"kind"`
	Class   string `json:"class,omitempty"`
	Count   int    `json:"count"`
	Seconds int    `json:"seconds,omitempty"`
}

// LastExit is state/last-exit.json. It holds codes and counts only.
type LastExit struct {
	Code            int          `json:"code"`
	Reason          string       `json:"reason"` // ok, write_failed, source_failed, close_failed, released_pending, write_pending
	At              string       `json:"at"`
	SettingsUnsaved bool         `json:"settingsUnsaved,omitempty"`
	ReadStalled     bool         `json:"readStalled,omitempty"`
	Committed       int          `json:"committed,omitempty"`
	Skipped         int          `json:"skipped,omitempty"`
	LastClass       string       `json:"lastClass,omitempty"`
	Faults          []FaultCount `json:"faults,omitempty"`
	CloseFailed     bool         `json:"closeFailed,omitempty"`
	Lost            int          `json:"lost,omitempty"`
	Unconfirmed     int          `json:"unconfirmed,omitempty"`
}

// RunMarker is state/running.json. It exists from before the first session
// starts until a clean exit has saved the preference and LastExit. Its
// presence at start means the previous end is unproven. One that is emptied,
// torn or damaged also says that settings.json may be missing a pause.
type RunMarker struct {
	Since string `json:"since"`
}

// State reads and writes the files under the state directory.
type State struct{ Dir string }

func (s State) lastExitPath() string { return filepath.Join(s.Dir, "last-exit.json") }
func (s State) markerPath() string   { return filepath.Join(s.Dir, "running.json") }

func (s State) ensure() error { return os.MkdirAll(s.Dir, 0o700) }

// Files of the state directory that hold what belongs to a pause beside the
// preference itself. What is in them is pause's concern, not this package's.
const (
	PauseEndFile  = "pause.json"      // when a timed pause ends
	PauseSaidFile = "pause-said.json" // when a pause without end was last spoken of
)

// stateLimit is well above anything these files hold.
const stateLimit = 4 << 10

// Read returns a file of the state directory, nil when it is not there or
// cannot be read.
func (s State) Read(name string) []byte {
	f, err := os.Open(filepath.Join(s.Dir, name))
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, stateLimit+1))
	if err != nil || len(b) > stateLimit {
		return nil
	}
	return b
}

// Write replaces such a file.
func (s State) Write(name string, b []byte) error {
	if err := s.ensure(); err != nil {
		return err
	}
	return WriteAtomic(filepath.Join(s.Dir, name), b)
}

// Remove takes it away; where that fails it is emptied, which reads as nothing.
func (s State) Remove(name string) error {
	path := filepath.Join(s.Dir, name)
	err := os.Remove(path)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return os.Truncate(path, 0)
}

// ReadLastExit returns nil when absent or unreadable (treated as unknown).
func (s State) ReadLastExit() *LastExit {
	b, err := os.ReadFile(s.lastExitPath())
	if err != nil {
		return nil
	}
	var e LastExit
	if strictjson.Decode(b, &e) != nil {
		return nil
	}
	return &e
}

// A clean exit may include retries that eventually succeeded. Source,
// loss, uncertain or terminal faults contradict a successful result.
func (e *LastExit) successfulWrites() bool {
	if e.CloseFailed || e.Lost != 0 || e.Unconfirmed != 0 {
		return false
	}
	if len(e.Faults) == 0 {
		return e.LastClass == ""
	}
	seen := map[string]bool{}
	for _, f := range e.Faults {
		if f.Kind != "Class" || f.Count <= 0 || f.Seconds != 0 || seen[f.Class] {
			return false
		}
		switch f.Class {
		case "busy", "io", "unknown", "untrusted", "full":
			seen[f.Class] = true
		default:
			return false
		}
	}
	return seen[e.LastClass]
}

// Recovery reads what the previous run left, under the library lock and before
// loading preferences. unproven: it did not end properly, which the user is
// told. unsaved: settings.json may be missing a pause.
func (s State) Recovery() (last *LastExit, unproven, unsaved bool) {
	last = s.ReadLastExit()
	marker, held, since := s.marker()
	// One older than the marker is an earlier run's, left behind.
	if last != nil && validInstant(since) && validInstant(last.At) && last.At < since {
		last = nil
	}
	unsaved = held || last != nil && last.SettingsUnsaved
	if last == nil {
		_, err := os.Stat(s.lastExitPath())
		return nil, marker || !errors.Is(err, os.ErrNotExist), unsaved
	}
	// A complete failure record is useful for reporting, but only a
	// successful exit is evidence of a proper end. Never forward free-form or
	// inconsistent data from a damaged file to the page.
	if !validInstant(last.At) || last.Committed < 0 || last.Skipped < 0 || last.Lost < 0 || last.Unconfirmed < 0 {
		return nil, true, unsaved
	}
	switch {
	case last.Code == 0 && last.Reason == "ok":
		return last, marker || !last.successfulWrites(), unsaved
	case last.Code == 10 && last.Reason == "write_failed",
		last.Code == 11 && last.Reason == "source_failed",
		last.Code == 12 && last.Reason == "close_failed",
		last.Code == -1 && (last.Reason == "released_pending" || last.Reason == "write_pending"):
		return last, true, unsaved
	default:
		return nil, true, unsaved
	}
}

// marker reports whether a run marker is there, whether it no longer reads as
// one, and if it does, since when.
func (s State) marker() (present, held bool, since string) {
	b, err := os.ReadFile(s.markerPath())
	if errors.Is(err, os.ErrNotExist) {
		return false, false, ""
	}
	var m RunMarker
	if err != nil || strictjson.Decode(b, &m) != nil {
		return true, true, ""
	}
	return true, false, m.Since
}

// HoldMarker empties the run marker in place, so that the next run starts
// paused. Unlike a replacement this needs no new file and no space, so it
// works where the preference could not be saved.
func (s State) HoldMarker() error {
	if err := s.ensure(); err != nil {
		return err
	}
	f, err := os.OpenFile(s.markerPath(), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// SetAsideLastExit keeps the previous run's record for a report, out of the
// way of the next reading: a run that ends without writing one must not be
// described by an older one. A record that cannot be moved is emptied.
func (s State) SetAsideLastExit() error {
	err := os.Rename(s.lastExitPath(), filepath.Join(s.Dir, "previous-exit.json"))
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	_ = os.Truncate(s.lastExitPath(), 0)
	return err
}

func (s State) WriteLastExit(e LastExit) error {
	if err := s.ensure(); err != nil {
		return err
	}
	b, _ := json.Marshal(e)
	return WriteAtomic(s.lastExitPath(), append(b, '\n'))
}

// MarkerPresent reports whether a previous run did not finish cleanly.
// An unreadable state directory counts as present (unproven).
func (s State) MarkerPresent() bool {
	_, err := os.Stat(s.markerPath())
	return err == nil || !errors.Is(err, os.ErrNotExist)
}

func (s State) WriteMarker(m RunMarker) error {
	if err := s.ensure(); err != nil {
		return err
	}
	b, _ := json.Marshal(m)
	return WriteAtomic(s.markerPath(), append(b, '\n'))
}

// ClearMarker removes only our own marker file.
func (s State) ClearMarker() error {
	err := os.Remove(s.markerPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
