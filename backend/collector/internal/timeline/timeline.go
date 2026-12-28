// Package timeline turns ordered point observations into groups of evidence
// for UTC seconds. Storage, arbitration and idle policy live outside this package.
package timeline

import (
	"time"

	"ohmytai/backend/collector/observe"
)

type State uint8

const (
	Active State = iota
	Idle
	Video
	StartupIdle
)

// Point has passed the privacy gate. An exclusion retains only the rule
// inputs that Record needs to create its anonymous stop.
type Point struct {
	observe.Sample
	Paused, Excluded, Reset bool
	Changed                 bool // native source could not confirm the same foreground
}

func (p Point) blocked() bool {
	return p.Paused || p.Sleeping || p.Locked || p.Invalid || p.Excluded || p.App == ""
}

type Clock struct {
	have, ready, starting bool
	reset, broken         bool
	last                  Point
	open                  Span
}

// A little jitter is expected from the scheduler. Never infer a run of use
// from a stalled message pump, a wall-clock jump or a missing observation.
func continuous(a, b Point) bool {
	if b.Lost || b.Tick < a.Tick || b.Tick-a.Tick > 1500 {
		return false
	}
	wall := b.At.UTC().Sub(a.At.UTC())
	skew := wall - time.Duration(b.Tick-a.Tick)*time.Millisecond
	return wall >= 0 && skew >= -250*time.Millisecond && skew <= 250*time.Millisecond
}

// Push closes zero, one or two complete UTC seconds, in order. The open
// second is a high-water mark independent of continuity: a lost frame or
// wall-clock correction invalidates inference, never an observed stop.
func (c *Clock) Push(p Point) (out []Span) {
	c.reset = c.reset || p.Reset
	if c.have && p.Tick < c.last.Tick {
		return
	} // late, including an old Lost marker
	if p.At.IsZero() || p.At.Year() < 1 || p.At.Year() > 9999 {
		c.breakSequence()
		return
	}
	sec := p.At.Unix()
	if c.have && sec < c.open.Start {
		c.breakSequence()
		c.last.Tick = p.Tick
		return
	}
	same := c.have && sec == c.open.Start
	resuming := c.reset && !p.Paused
	missedPause := resuming && !c.last.Paused
	linked := c.have && !c.broken && !missedPause && continuous(c.last, p)
	if !same {
		out = c.closeSeconds(p, sec, linked)
		c.open = Span{Start: sec}
	}
	partial := p.At.Nanosecond() != 0
	if resuming && (same || partial) {
		// The gate has changed. A paused frame may have been missed or
		// delivered in the previous second. Do not backdate the resume.
		c.open.Paused = true
	}
	if !linked && (same || partial && (c.have || c.broken || p.Lost)) {
		c.open.Unknown = true
	}
	c.open.observeStops(p)
	c.starting = (c.starting && linked || !c.have) && !c.broken && !c.reset && !p.Lost
	if !linked || c.reset {
		c.ready = false
	}
	if c.open.stopped() {
		c.ready, c.starting = false, false
		c.open.Candidates = nil
	} else {
		baseline := linked && !c.reset && !c.last.blocked()
		c.observeForeground(p, baseline)
	}
	c.have, c.last, c.broken, c.reset = true, p, false, false
	return
}

func (c *Clock) closeSeconds(p Point, sec int64, linked bool) []Span {
	if !c.have || !linked && !c.open.stopped() {
		return nil
	}
	c.open.End = c.open.Start + 1
	// At most 1500 ms plus 250 ms of skew can cross two boundaries.
	// The intervening second has its own evidence.
	if linked && sec == c.open.End+1 {
		if v, ok := c.between(p); ok {
			return []Span{c.open, {Start: c.open.End, End: sec, Candidates: []Candidate{v}}}
		}
		c.starting = false // never resume prior history over a gap
	}
	return []Span{c.open}
}

// between only carries a state supported on both sides of a whole second.
// Never copy the preceding group's votes: an input belongs to one sample,
// and the last foreground may differ from the group's eventual winner.
func (c *Clock) between(p Point) (Candidate, bool) {
	a := c.last
	if c.reset || p.Changed || c.open.stopped() || a.blocked() || p.blocked() ||
		a.App != p.App || a.Browser != p.Browser || a.Mode != p.Mode ||
		a.Video != p.Video || !stableInput(a, p) {
		return Candidate{}, false
	}
	v := Candidate{App: a.App}
	// Over a change of site the second is the app's, of no site.
	if a.Domain == p.Domain {
		v.Domain = a.Domain
	}
	switch {
	case a.Video:
		v.State = Video
	case c.ready:
		v.State = Idle
	case c.starting:
		v.State = StartupIdle // writer still requires adjacent idle history
	default:
		return Candidate{}, false
	}
	return v, true
}

// An unchanged last-input clock covers the interval. A new reading already
// in the right endpoint's UTC second belongs to that sample alone. Otherwise
// its timing is ambiguous, so don't project an idle or video second over it.
func stableInput(a, b Point) bool {
	if a.Tick>>32 != b.Tick>>32 || a.Input > uint32(a.Tick) || b.Input > uint32(b.Tick) {
		return false
	}
	if a.Input == b.Input {
		return true
	}
	age := time.Duration(uint32(b.Tick)-b.Input) * time.Millisecond
	return b.Input >= uint32(a.Tick) && age <= time.Duration(b.At.Nanosecond())
}

func (c *Clock) breakSequence() {
	c.broken = true
	c.ready, c.starting = false, false
	c.open.Candidates = nil
}

func (c *Clock) observeForeground(p Point, baseline bool) {
	input := false
	if baseline {
		prior := c.last
		// Input must be a fresh reading from this sampling interval. A wrap,
		// regression or injected future timestamp invalidates the baseline.
		switch {
		case p.Tick>>32 != prior.Tick>>32 || p.Input < prior.Input || p.Input > uint32(p.Tick):
			c.ready, c.starting = false, false
		case p.Input != prior.Input:
			input = p.Input >= uint32(prior.Tick)
			if !input {
				c.ready, c.starting = false, false
			}
		}
	}
	if input || p.Video {
		c.ready, c.starting = true, false
	}
	switch {
	case input:
		c.open.add(Candidate{Active, p.App, p.Domain})
	case p.Video:
		c.open.add(Candidate{Video, p.App, p.Domain})
	case c.ready:
		c.open.add(Candidate{Idle, p.App, p.Domain})
	case c.starting:
		c.open.add(Candidate{StartupIdle, p.App, p.Domain})
	}
	if c.open.Unknown {
		c.ready, c.starting = false, false
	}
}
