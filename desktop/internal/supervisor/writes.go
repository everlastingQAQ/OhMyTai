package supervisor

import (
	"errors"
	"slices"
	"time"

	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/settings"
)

// Totals include completed sessions only. A live snapshot is added to this
// base for display. The same store can host several source sessions.
type writeTotals struct {
	committed, skipped, lost, unconfirmed int
	lastClass                             string
	faults                                []settings.FaultCount
}

func (t *writeTotals) add(w collector.WriteState, faults []collector.Fault) {
	t.committed += w.CommittedSeconds
	t.skipped += w.SkippedSeconds
	t.lost += w.LostConfirmed
	t.unconfirmed += w.Unconfirmed
	for _, f := range faults {
		if f.Kind == "Class" {
			t.lastClass = f.Class
		}
		i := slices.IndexFunc(t.faults, func(x settings.FaultCount) bool { return f.Kind == x.Kind && f.Class == x.Class })
		if i < 0 {
			i = len(t.faults)
			t.faults = append(t.faults, settings.FaultCount{Kind: f.Kind, Class: f.Class})
		}
		t.faults[i].Count++
		t.faults[i].Seconds += f.Seconds
	}
}

func (t *writeTotals) view(w collector.WriteState, now time.Time) WriteView {
	v := WriteView{State: w.State, Class: w.Class,
		Lost: t.lost + w.LostConfirmed, Unconfirmed: t.unconfirmed + w.Unconfirmed,
		Committed: t.committed + w.CommittedSeconds, Skipped: t.skipped + w.SkippedSeconds,
		Pending: w.PendingSeconds, Full: w.Full, Near: w.NearCapacity}
	v.Delayed = in(w.State, "stalled", "retrying", "delayed") && !w.LastCommit.IsZero() && now.Sub(w.LastCommit) >= 30*time.Second
	v.OK = w.State == "ok" && !v.Full && v.Lost == 0 && v.Unconfirmed == 0
	return v
}

// One consumer drains both coalescing channels. They can close well before
// Done (e.g. a provider is blocked). Join this observer before closing the
// Store, restarting a source or using its final counts in last-exit.
func (s *Supervisor) watch(gen uint64, sess *collector.Session) {
	joined := make(chan struct{})
	s.mu.Lock()
	s.observed = joined
	s.mu.Unlock()
	go func() {
		days, writes := sess.Changes(), sess.WriteStateChanges()
		timer := time.NewTimer(30 * time.Second)
		timer.Stop()
		defer timer.Stop()
		var alert <-chan time.Time
		refresh := func() {
			w := sess.WriteState()
			timer.Stop()
			alert = nil
			if writes != nil && w.PendingSeconds > 0 && !w.LastCommit.IsZero() {
				// The class may remain retrying/stalled past the deadline,
				// so there may be no further state transition to wake us.
				if wait := time.Until(w.LastCommit.Add(30 * time.Second)); wait > 0 {
					timer.Reset(wait)
					alert = timer.C
				}
			}
			s.publishWrite(sess, w, false)
		}
		refresh()
		for days != nil || writes != nil {
			select {
			case ch, ok := <-days:
				if !ok {
					days = nil
				} else if s.d.OnChange != nil {
					s.d.OnChange(ch, gen)
				}
			case _, ok := <-writes:
				if !ok {
					writes = nil
				}
				refresh()
			case <-alert:
				refresh()
			}
		}
		<-sess.Done()
		s.publishWrite(sess, sess.WriteState(), true)
		close(joined)
		select {
		case s.events <- event{kind: "session-done", gen: gen, sess: sess}:
		case <-s.stopBegan:
		}
	}()
}

func (s *Supervisor) publishWrite(sess *collector.Session, w collector.WriteState, final bool) {
	var faults []collector.Fault
	var result error
	if final {
		result = sess.Wait()
		faults = sess.Faults()
	}
	s.mu.Lock()
	if s.sess != sess {
		s.mu.Unlock()
		return
	}
	v := s.totals.view(w, time.Now())
	if final {
		s.totals.add(w, faults)
		s.writeFailed = s.writeFailed || errors.Is(result, collector.ErrWrite) || v.Lost > 0 || v.Unconfirmed > 0
		s.sourceFailed = s.sourceFailed || errors.Is(result, collector.ErrSource)
		s.closeFailed = s.closeFailed || s.totals.lastClass == "close_failed"
	}
	if s.st.Write == v {
		s.mu.Unlock()
		return
	}
	s.st.Write = v
	s.bumpLocked()
	st := s.st
	s.mu.Unlock()
	s.emit(st)
}

func (s *Supervisor) exitRecord(result Result, unsaved bool) settings.LastExit {
	s.mu.Lock()
	w := s.st.Write
	le := settings.LastExit{Code: result.Code, Reason: result.Reason, SettingsUnsaved: unsaved,
		ReadStalled: s.readStall, Lost: w.Lost, Unconfirmed: w.Unconfirmed, Committed: w.Committed, Skipped: w.Skipped,
		LastClass: s.totals.lastClass, Faults: slices.Clone(s.totals.faults), CloseFailed: s.closeFailed}
	s.mu.Unlock()
	le.At = s.d.Now().UTC().Format(time.RFC3339)
	return le
}
