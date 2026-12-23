package collector

import (
	"time"

	"ohmytai/backend/collector/internal/recording"
)

type WriteState = recording.WriteState
type Loss = recording.Loss

// Fault records only a category and counts. Never include source errors,
// paths, application or site data in an exit record.
type Fault struct {
	Kind, Class string
	Seconds     int
}

func (s *Session) WriteState() WriteState             { return s.pending.Snapshot(s.store.Activity()) }
func (s *Session) WriteStateChanges() <-chan struct{} { return s.pending.Changes() }
func (s *Session) Losses() []Loss                     { return s.pending.Losses() }
func (s *Session) RetryNow()                          { s.pending.RetryNow() }

// Abandon is effective only after stopping. It cancels waits and retries,
// never a transaction already inside SQLite. WaitWrites still waits for it.
func (s *Session) Abandon() {
	select {
	case <-s.stopping:
		s.pending.Abandon()
	default:
	}
}

func (s *Session) Faults() []Fault {
	var out []Fault
	state := s.WriteState()
	if state.LostConfirmed > 0 {
		out = append(out, Fault{Kind: "WriteLost", Seconds: state.LostConfirmed})
	}
	if state.Unconfirmed > 0 {
		out = append(out, Fault{Kind: "WriteUnconfirmed", Seconds: state.Unconfirmed})
	}
	if class := s.pending.LastClass(); class != "" {
		out = append(out, Fault{Kind: "Class", Class: class})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sourceFault {
		out = append(out, Fault{Kind: "Source"})
	}
	return out
}

// Time alone can change the state even if a provider or a disk never
// returns. Avoid polling at the sampling rate when no data is pending.
func (s *Session) watch(stop <-chan struct{}) {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-stop:
			return
		case <-timer.C:
			state := s.WriteState()
			interval := time.Second
			if state.PendingSeconds > 0 {
				interval = 250 * time.Millisecond
			}
			timer.Reset(interval)
		}
	}
}
