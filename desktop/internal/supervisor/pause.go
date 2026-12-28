package supervisor

// The end of a timed pause, and the word about one without an end. What an end
// is and when it has passed, package pause says; here it is kept on disk under
// the library lock, and recording goes on when it has passed. All of this runs
// on the loop goroutine, or before it takes commands.
//
// An end exists only while it is on disk and belongs to the saved pause. A
// pause asked for is never ended by doubt.

import (
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/pause"
	"ohmytai/desktop/internal/settings"
)

// recheck asks the loop to compare the end with the clock. It does not block:
// with the loop that busy, there is another occasion soon.
func (s *Supervisor) recheck() {
	select {
	case s.events <- event{kind: "pause-check"}:
	default:
	}
}

// RecheckPause is for whatever may have moved the clock past the end unseen by
// the timer: a wake from sleep, an unlocked session, a changed time or zone.
func (s *Supervisor) RecheckPause() { s.recheck() }

// Minute is for something that already runs about once a minute. It compares
// the end with the clock, and reports that a pause without an end is to be
// spoken of now. inUse: someone is at the computer.
func (s *Supervisor) Minute(inUse bool) (remind bool) {
	v, e := s.local().call(func() (any, *ipc.Error) {
		s.checkPause()
		s.mu.Lock()
		open := s.st.Phase == Paused && s.end == nil && s.markerOwned && !s.storageUnsafe
		s.mu.Unlock()
		if !s.reminder.Tick(s.d.Now(), open, inUse) {
			return false, nil
		}
		if err := s.d.State.Write(settings.PauseSaidFile, s.reminder.EncodeSaid()); err != nil {
			s.d.Logf("pause_said_unsaved")
		}
		return true, nil
	})
	return e == nil && v.(bool)
}

// loadEnd reads the end that belongs to the pause in set. held: the last run
// left a change that may have been a pause unsaved; nothing older than that
// says how long it was to last.
func (s *Supervisor) loadEnd(set settings.Settings, held bool) *pause.End {
	s.reminder.DecodeSaid(s.d.State.Read(settings.PauseSaidFile))
	if held {
		if err := s.d.State.Remove(settings.PauseEndFile); err != nil {
			s.d.Logf("pause_end_kept")
		}
		return nil
	}
	b := s.d.State.Read(settings.PauseEndFile)
	if len(b) == 0 || !set.Paused {
		return nil
	}
	// One that cannot be used is left alone: a later version may read it.
	end, err := pause.Decode(b)
	if err != nil || end.Rev != set.Rev || end.Consent != set.Consent.At {
		return nil
	}
	return &end
}

// keepEnd writes the end of the pause just saved as set. Without that write
// the pause has no end, which is told at once.
func (s *Supervisor) keepEnd(end pause.End, set settings.Settings) bool {
	end.Rev, end.Consent = set.Rev, set.Consent.At
	if err := s.d.State.Write(settings.PauseEndFile, end.Encode()); err != nil {
		s.d.Logf("pause_end_unsaved")
		s.dropEnd()
		s.update(func(st *Status) {
			st.Resumes = ""
			st.EndsLost++
		})
		return false
	}
	s.mu.Lock()
	s.end = &end
	s.mu.Unlock()
	return true
}

// dropEnd leaves the pause, if there is one, without an end.
func (s *Supervisor) dropEnd() {
	s.mu.Lock()
	s.end = nil
	s.mu.Unlock()
	s.disarm()
	if err := s.d.State.Remove(settings.PauseEndFile); err != nil {
		s.d.Logf("pause_end_kept")
	}
}

// save is every save of the preference while a run owns it. The end goes along
// to the new revision, so that changing something else keeps it.
func (s *Supervisor) save(set settings.Settings) (settings.Settings, error) {
	saved, err := s.d.Settings.Save(set)
	if err == nil {
		s.follow(saved)
	}
	return saved, err
}

// follow moves the end to the preference as saved now, or lets it go with a
// pause that is over.
func (s *Supervisor) follow(set settings.Settings) {
	s.mu.Lock()
	end := s.end
	s.mu.Unlock()
	switch {
	case end == nil || end.Rev == set.Rev && set.Paused:
	case !set.Paused || end.Consent != set.Consent.At:
		s.dropEnd()
	default:
		s.keepEnd(*end, set)
	}
}

func (s *Supervisor) disarm() {
	if s.alarm != nil {
		s.alarm()
		s.alarm = nil
	}
}

// checkPause compares the end with the clock: recording goes on, or the one
// timer is set anew.
func (s *Supervisor) checkPause() {
	s.disarm()
	s.mu.Lock()
	end, phase, busy, sess := s.end, s.st.Phase, s.busyOp, s.sess
	s.mu.Unlock()
	if end == nil || s.d.Zone == nil {
		s.publishResumes()
		return
	}
	now := s.d.Now()
	loc, _ := s.d.Zone.Current()
	at, verdict := end.Check(now, loc)
	switch verdict {
	case pause.Doubt:
		s.d.Logf("pause_end_doubted")
		s.dropEnd()
	case pause.Waiting:
		s.alarm = s.d.AfterFunc(at.Sub(now), s.recheck)
	case pause.Passed:
		// Else it is compared again once the pause can be ended.
		if phase == Paused && busy == "" && sess != nil {
			s.endPause()
			return
		}
	}
	s.publishResumes()
}

// endPause goes on recording because the time has come. Where that cannot be
// saved, the pause stays, now without an end, and the user is told.
func (s *Supervisor) endPause() {
	if _, e := s.resumeRecording(s.local()); e == nil {
		return
	}
	s.dropEnd()
	s.update(func(st *Status) { st.Overdue, st.Resumes = true, "" })
}

// resumes is what the status says of the end; callers hold s.mu.
func (s *Supervisor) resumesLocked() string {
	if s.end == nil || !s.st.Paused || s.d.Zone == nil {
		return ""
	}
	loc, _ := s.d.Zone.Current()
	return s.end.Label(s.d.Now(), loc, s.language())
}

// publishResumes tells the end anew where its words have changed.
func (s *Supervisor) publishResumes() {
	s.mu.Lock()
	text := s.resumesLocked()
	same := s.st.Resumes == text
	s.mu.Unlock()
	if !same {
		s.update(func(st *Status) { st.Resumes = text })
	}
}
