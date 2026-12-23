package timeline

import "slices"

const MaxCandidates = 32

type Candidate struct {
	State       State
	App, Domain string
}

// Span groups one second's candidates. Stop evidence is kept separately
// so even an overflowing group cannot evict a known reason. All exclusions
// produce the same anonymous cause, so only one rule match is needed.
type Span struct {
	Start, End                        int64
	Candidates                        []Candidate
	Exclusion                         Candidate
	Unknown, Locked, Sleeping, Paused bool
}

func (s *Span) stopped() bool {
	return s.Unknown || s.Locked || s.Sleeping || s.Paused || s.Exclusion.App != ""
}

func (s *Span) observeStops(p Point) {
	s.Paused = s.Paused || p.Paused
	s.Locked = s.Locked || p.Locked
	s.Sleeping = s.Sleeping || p.Sleeping
	if p.Excluded {
		s.Exclusion = Candidate{Idle, p.App, p.Domain}
	}
	if p.Invalid || p.App == "" && !p.Locked && !p.Sleeping && !p.Paused {
		s.Unknown = true
	}
}

func (s *Span) add(v Candidate) {
	if slices.Contains(s.Candidates, v) {
		return
	}
	if len(s.Candidates) == MaxCandidates {
		s.Unknown = true
		s.Candidates = nil
		return
	}
	s.Candidates = append(s.Candidates, v)
}
