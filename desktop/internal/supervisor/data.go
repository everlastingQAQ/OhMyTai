package supervisor

import (
	"context"
	"errors"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/correction"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/settings"
)

// What the data features (backup, restore, export) need of the supervisor:
// a consistent copy, a day as the views read it, and a while without a Store.
// The supervisor knows nothing of what they make of it.

var (
	// ErrUnavailable: nothing is open to read, or a phase that allows no
	// replacement of the data.
	ErrUnavailable error = dataError("unavailable")
	// ErrBusy: something else is under way, try again shortly.
	ErrBusy error = dataError("busy")
	// ErrNotClosed: the Store's close is unproven, so nothing may be replaced.
	ErrNotClosed error = dataError("not_closed")
)

// dataError carries a fixed code for whoever reports the failure.
type dataError string

func (e dataError) Error() string { return "supervisor: " + string(e) }
func (e dataError) Code() string  { return string(e) }

var readable = []string{Recording, Paused, SourceRetry, SourceError}

// Restorable reports whether the data may be replaced in this state. Besides
// the working ones, those where the data itself may be what is wrong: not a
// close that was not proven, an unsafe directory, an unfinished replacement,
// unreadable settings or a database of a later version.
func Restorable(phase, code string) bool {
	switch phase {
	case RecoveryNeed:
		return code == "recovery_needed" || code == "replaced" || code == "repair"
	case StorageError:
		return code == "storage" || code == "write" || code == "disk_full"
	}
	return phase == ConsentNeeded || in(phase, readable...)
}

// Snapshot writes a consistent copy of the open database to dst, which must
// not exist, and returns the settings, names and corrections in force.
// Recording goes on; its writes wait while the database is copied.
func (s *Supervisor) Snapshot(ctx context.Context, dst string) (settings.Settings, appnames.Doc, correction.List, error) {
	s.mu.Lock()
	ph, store, gate, set, names, ready := s.st.Phase, s.store, s.gate, s.set.Clone(), s.names.doc.Clone(), s.settingsReady
	corrections := s.corr.list
	s.mu.Unlock()
	if !in(ph, readable...) || !ready || store == nil || gate == nil {
		return set, names, corrections, ErrUnavailable
	}
	release, ok := gate.hold()
	if !ok {
		return set, names, corrections, ErrUnavailable
	}
	defer release()
	return set, names, corrections, store.Snapshot(ctx, dst)
}

// Day reads one day as the views show it, with the settings in force. A date
// the zone skips is an empty day.
func (s *Supervisor) Day(ctx context.Context, date string) (dayview.Day, settings.Settings, error) {
	return s.DayIn(ctx, date, s.language())
}

// DayIn is Day with the names made up for apps in l, for who reads many days
// and has to say them all alike.
func (s *Supervisor) DayIn(ctx context.Context, date string, l lang.Lang) (dayview.Day, settings.Settings, error) {
	_, rev := s.d.Zone.Current()
	var day dayview.Day
	r, e := s.reader(rev)
	if e == nil {
		var catalog *registry
		x := s.namesIndex()
		day, _, catalog, e = r.day(ctx, date)
		if e == nil {
			presentIn(&day, x, catalog, l)
		}
	}
	s.mu.Lock()
	set := s.set.Clone()
	s.mu.Unlock()
	switch {
	case e == nil:
		return day, set, nil
	case e.Code == ipc.CodeBadDate:
		day = dayview.Day{}
		day.Snapshot.Unified.Date = date
		return day, set, nil
	case e.Retry || e.Code == ipc.CodeZoneStale:
		return day, set, ErrBusy
	}
	return day, set, ErrUnavailable
}

// Exclusive stops recording, closes the Store and runs job, then reads the
// files again and goes on as they say: a pause stays a pause, and without
// consent nothing records. It returns when job has, with job's error.
func (s *Supervisor) Exclusive(job func(ctx context.Context) error) error {
	done := make(chan error, 1)
	_, e := s.local().call(func() (any, *ipc.Error) {
		s.mu.Lock()
		ph, code, unsaved, ready := s.st.Phase, s.st.Code, s.unsaved, s.settingsReady
		sess, st, gate, gen, observed := s.sess, s.store, s.gate, s.gen, s.observed
		s.mu.Unlock()
		// A preference not yet saved would be lost with the file it is for.
		if !Restorable(ph, code) || unsaved || !ready || !s.beginOp("swap", Reconfiguring) {
			done <- ErrUnavailable
			return nil, nil
		}
		go func() {
			ev := event{kind: "swapped", gen: gen, done: done}
			defer func() { s.post(ev) }()
			ev.err, ev.werr = shutdown(sess, st, gate, s.d.T, nil, observed)
			switch {
			case ev.werr != nil || errors.Is(ev.err, activity.ErrCloseFailed):
				ev.err = ErrNotClosed
			// A last write that failed does not keep the data from being
			// replaced: the Store is closed, and damaged data fails writes.
			// The job reads and writes the data: what an open asks, so does it.
			case s.checkStorage() != nil, s.resume() != nil:
				ev.err = ErrUnavailable
			default:
				ev.err = job(s.life)
			}
		}()
		return nil, nil
	})
	if e != nil {
		return ErrUnavailable
	}
	select {
	case err := <-done:
		return err
	case <-s.finished:
		select {
		case err := <-done:
			return err
		default:
			return ErrUnavailable
		}
	}
}

func (s *Supervisor) resume() error {
	if s.d.Resume == nil {
		return nil
	}
	return s.d.Resume()
}

// onSwapped forgets the closed Store and everything read from the files, reads
// them again and opens as a start would.
func (s *Supervisor) onSwapped(e event) {
	// The caller hears how the job went once the new state is being set up.
	defer func() { e.done <- e.err }()
	s.mu.Lock()
	s.busyOp = ""
	stopping := s.stopReq
	s.store, s.sess, s.gate, s.observed = nil, nil, nil, nil
	s.earliest, s.hasEarliest, s.earliestUnknown = time.Time{}, false, false
	s.catalog = nil
	if e.werr != nil {
		s.closeFailed = true
	}
	failed, before := s.closeFailed, s.set.Clone()
	s.srcFails = nil
	s.mu.Unlock()
	s.art.clear()
	s.icons.bump()
	s.prefetch.reset()
	if stopping {
		return
	}
	if failed {
		s.setPhase(StorageError, "close_failed")
		return
	}
	s.mu.Lock()
	s.retryFrom = "start"
	s.mu.Unlock()
	if err := s.resume(); err != nil {
		s.setPhase(StorageError, "swap")
		return
	}
	lr, err := s.d.Settings.Load()
	if err != nil || lr.Reset {
		s.setPhase(StorageError, "settings_io")
		return
	}
	s.loadNames()
	s.loadCorrections()
	s.loadSuggestions()
	s.loaded()
	s.mu.Lock()
	s.retryFrom = "open"
	s.mu.Unlock()
	// A replacement keeps the pause there was and brings none with it; its end
	// follows the same way.
	s.follow(lr.Settings)
	s.update(func(st *Status) {
		s.set = lr.Settings
		s.applySettingsLocked(st, lr.Settings)
		st.Resumes = s.resumesLocked()
	})
	if stale := disallowedIconKeys(before, lr.Settings); len(stale) > 0 {
		s.icons.delete(stale...)
	}
	s.afterSettings()
}
