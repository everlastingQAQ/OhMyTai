package supervisor

import (
	"time"

	"ohmytai/desktop/internal/settings"
)

// How the last run ended decides what this one tells the user and whether it
// starts paused. Whether the database is fit to record into is not decided
// here: activity.Open does that.
//
// Only a change that may have been a pause, and never reached settings.json,
// starts the next run paused. Until it is saved the run marker is held.

type lastRun struct {
	exit     *settings.LastExit // nil: no usable record
	unproven bool               // the end was not proper: the user is told
	unsaved  bool               // settings.json may be missing a pause
}

// readLastRun is called under the library lock, before this run writes its
// marker over the evidence.
func readLastRun(state settings.State) lastRun {
	exit, unproven, unsaved := state.Recovery()
	return lastRun{exit, unproven, unsaved}
}

type begun struct {
	marker settings.RunMarker
	forced bool // paused by us, not by the user
}

// beginRun marks this run as started and saves what loading the preference
// requires. A run that only ended badly records on as the preference says.
// On error it returns a fixed code. A kill at any step leaves the next run
// the same decision.
func (s *Supervisor) beginRun(last lastRun, lr *settings.LoadResult) (begun, string, error) {
	run := begun{marker: settings.RunMarker{Since: s.d.Now().UTC().Format(time.RFC3339)}}
	mark := func() error { return s.d.State.WriteMarker(run.marker) }
	first := mark
	if last.unsaved {
		first = s.d.State.HoldMarker
	}
	if err := first(); err != nil {
		return run, "marker", err
	}
	// Without consent nothing records, and a grant says whether to.
	run.forced = last.unsaved && !lr.Settings.Paused && lr.Settings.Consent.Granted
	if run.forced {
		lr.Settings.Paused = true
	}
	if run.forced || lr.Reset || lr.Created || lr.Invalidated || lr.Migrated {
		saved, err := s.d.Settings.Save(lr.Settings)
		if err != nil {
			return run, "settings_io", err
		}
		lr.Settings = saved
	}
	// This run has begun: the marker stands for it, not the previous record.
	if err := s.d.State.SetAsideLastExit(); err != nil {
		s.d.Logf("last_exit_kept") // for reports only: no reason to stop
	}
	if last.unsaved { // the pause is on disk now
		if err := mark(); err != nil {
			return run, "marker", err
		}
	}
	return run, "", nil
}

// holdPause holds the run marker if the change now being saved, or waiting to
// be saved, may be a pause: one that says so, or any while paused. Once held,
// every call marks it again until a save succeeds. Best effort.
func (s *Supervisor) holdPause(mayBePause bool) {
	s.mu.Lock()
	s.holding = s.holding || mayBePause || s.set.Paused
	held := s.holding && s.markerOwned && !s.storageUnsafe
	s.mu.Unlock()
	if held {
		if err := s.d.State.HoldMarker(); err != nil {
			s.d.Logf("marker_update_failed")
		}
	}
}

// releasePause restores the run marker once settings.json is up to date. A
// rewrite that fails is tried again until it succeeds.
func (s *Supervisor) releasePause() {
	s.mu.Lock()
	due := s.holding && !s.unsaved && !s.storageUnsafe
	owned, marker := s.markerOwned, s.marker
	s.mu.Unlock()
	if !due {
		return
	}
	if owned {
		if err := s.d.State.WriteMarker(marker); err != nil {
			s.d.Logf("marker_update_failed") // stays held: the safe side
			s.after(s.d.T.SettingsRetry, event{kind: "settings-retry"})
			return
		}
	}
	s.mu.Lock()
	s.holding = false
	s.mu.Unlock()
}
