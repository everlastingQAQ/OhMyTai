package settings

import (
	"encoding/json"
	"errors"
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
// presence at start means the previous end is unproven.
type RunMarker struct {
	Since string `json:"since"`
}

// State reads and writes the files under the state directory.
type State struct{ Dir string }

func (s State) lastExitPath() string { return filepath.Join(s.Dir, "last-exit.json") }
func (s State) markerPath() string   { return filepath.Join(s.Dir, "running.json") }

func (s State) ensure() error { return os.MkdirAll(s.Dir, 0o700) }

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

// Recovery reads the evidence under the library lock, before loading
// preferences. A failed read and an incomplete shutdown both require pause.
func (s State) Recovery() (*LastExit, bool) {
	last := s.ReadLastExit()
	marker := s.MarkerPresent()
	if last == nil {
		_, err := os.Stat(s.lastExitPath())
		return nil, marker || !errors.Is(err, os.ErrNotExist)
	}
	// A complete failure record is useful for reporting, but only a
	// successful exit is evidence for automatic recording. Never forward
	// free-form or inconsistent data from a damaged file to the page.
	if !validInstant(last.At) || last.Committed < 0 || last.Skipped < 0 || last.Lost < 0 || last.Unconfirmed < 0 {
		return nil, true
	}
	switch {
	case last.Code == 0 && last.Reason == "ok":
		return last, marker || last.SettingsUnsaved || !last.successfulWrites()
	case last.Code == 10 && last.Reason == "write_failed",
		last.Code == 11 && last.Reason == "source_failed",
		last.Code == 12 && last.Reason == "close_failed",
		last.Code == -1 && (last.Reason == "released_pending" || last.Reason == "write_pending"):
		return last, true
	default:
		return nil, true
	}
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
