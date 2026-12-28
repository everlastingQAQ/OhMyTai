package desktop

import "time"

// selectionGap is the least time between two changes of the window in front
// that are put down to selection events. A frame interrupts whatever is still
// being asked about the one before, and the longest question may take 800 ms
// from its frame: closer together, a page that keeps raising these events would
// keep every question, for the site and for video, from ever being answered.
const selectionGap = time.Second

// selections bounds how often selection events count. The first is acted on at
// once, as a change of tab by hand is; those that follow close on it are kept
// as one, and acted on when the gap has passed. Only another window in front
// drops one.
type selections struct {
	waiting bool
	acted   time.Time
}

func (s *selections) raise() { s.waiting = true }

// forget drops one that waits: it was of a window that is no longer in front,
// and would cost the next one a second.
func (s *selections) forget() { s.waiting = false }

// due reports whether one that waits is to be acted on now, and otherwise how
// long until it is; zero when none waits.
func (s *selections) due(now time.Time) (bool, time.Duration) {
	if !s.waiting {
		return false, 0
	}
	if left := s.acted.Add(selectionGap).Sub(now); left > 0 {
		return false, left
	}
	s.waiting, s.acted = false, now
	return true, 0
}
