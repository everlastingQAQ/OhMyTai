// Package zone owns the background's single time zone rule: the Go Location
// used for both today() and dayview.ReadDay, its revision zoneRev, the date
// run table sent to the page and the mapping of a UTC change range to the
// local dates it touches. Dates are decided only by dayview.Today; offset
// segments are walked in time order and never assumed monotonic (340 §8.1).
package zone

import (
	"sync"
	"time"

	"ohmytai/backend/activity/dayview"
)

// Run is a half-open Unix-second interval [Start, End) on one local date.
type Run struct {
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Date  string `json:"date"`
}

// Table is the zone.get payload.
type Table struct {
	ZoneRev    uint64 `json:"zoneRev"`
	Runs       []Run  `json:"runs"`
	ValidFrom  int64  `json:"validFrom"`
	ValidUntil int64  `json:"validUntil"`
}

// Span is how far the table reaches on either side of now.
const Span = 36 * time.Hour

// Source reports the system rule: a fingerprint that changes when the user
// changes zone settings, and the Location for it.
type Source func() (fingerprint string, loc *time.Location, err error)

// Provider holds the current rule. zoneRev starts at 1.
type Provider struct {
	checking sync.Mutex // serialize timer, user changes and wakeups
	mu       sync.Mutex
	src      Source
	loc      *time.Location
	fp       string
	mapped   bool
	rev      uint64
	fallback bool
	onChange []func(rev uint64)
}

// New initializes from src. On error it falls back to time.Local and
// reports Fallback() true (340 §4.2 step 3).
func New(src Source) *Provider {
	p := &Provider{src: src, rev: 1}
	fp, loc, err := src()
	if err != nil || loc == nil {
		p.loc, p.fallback = time.Local, true
	} else {
		p.loc, p.fp, p.mapped = loc, fp, true
	}
	return p
}

// Fixed returns a provider that never changes; used by tests and non-Windows.
func Fixed(loc *time.Location) *Provider {
	return New(func() (string, *time.Location, error) { return loc.String(), loc, nil })
}

// Current returns the Location and its revision together.
func (p *Provider) Current() (*time.Location, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loc, p.rev
}

func (p *Provider) Fallback() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fallback
}

// OnChange reports both rule changes and transitions into or out of fallback.
func (p *Provider) OnChange(f func(rev uint64)) {
	p.mu.Lock()
	p.onChange = append(p.onChange, f)
	p.mu.Unlock()
}

// Check retains the last usable rule on mapping errors. Recovery must also
// be published if the fingerprint is unchanged; only a rule change requires
// new date and data revision baselines.
func (p *Provider) Check() bool {
	p.checking.Lock()
	defer p.checking.Unlock()
	fp, loc, err := p.src()
	p.mu.Lock()
	fallback := err != nil || loc == nil
	changed := p.fallback != fallback
	if !fallback && (!p.mapped || fp != p.fp) {
		p.loc, p.fp, p.mapped = loc, fp, true
		p.rev++
		changed = true
	}
	p.fallback = fallback
	if !changed {
		p.mu.Unlock()
		return false
	}
	rev := p.rev
	cbs := append([]func(uint64){}, p.onChange...)
	p.mu.Unlock()
	for _, f := range cbs {
		f(rev)
	}
	return true
}

// TableAt builds the run table around now.
func (p *Provider) TableAt(now time.Time) Table {
	loc, rev := p.Current()
	a, b := now.Add(-Span).Truncate(time.Second), now.Add(Span).Truncate(time.Second)
	return Table{ZoneRev: rev, Runs: Runs(a, b, loc), ValidFrom: a.Unix(), ValidUntil: b.Unix()}
}

// Runs slices [a, b) into maximal runs of one local date, in time order.
// The same date may appear twice when a clock moves back over midnight.
func Runs(a, b time.Time, loc *time.Location) []Run {
	out := []Run{}
	walk(a, b, loc, func(s, e time.Time, d string) {
		if n := len(out); n > 0 && out[n-1].Date == d && out[n-1].End == s.Unix() {
			out[n-1].End = e.Unix()
			return
		}
		out = append(out, Run{Start: s.Unix(), End: e.Unix(), Date: d})
	})
	return out
}

// Dates lists the local dates [a, b) touches, deduplicated, in order of
// first appearance. Instants dayview.Today cannot represent are skipped.
func Dates(a, b time.Time, loc *time.Location) []string {
	seen := map[string]bool{}
	out := []string{}
	walk(a, b, loc, func(_, _ time.Time, d string) {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	})
	return out
}

// walk visits [a, b) as pieces of constant offset and constant local date.
// Inside an offset segment the local date is monotonic, so the next local
// midnight at that fixed offset ends a piece; the date itself always comes
// from dayview.Today.
func walk(a, b time.Time, loc *time.Location, visit func(s, e time.Time, date string)) {
	a, b = a.Truncate(time.Second), b.Truncate(time.Second)
	for t := a; t.Before(b); {
		lt := t.In(loc)
		_, segEndT := lt.ZoneBounds()
		segEnd := b
		if !segEndT.IsZero() && segEndT.Before(b) && segEndT.After(t) {
			segEnd = segEndT
		}
		_, off := lt.Zone()
		for u := t; u.Before(segEnd); {
			next := nextMidnight(u, off)
			if next.After(segEnd) {
				next = segEnd
			}
			if d, err := dayview.Today(u, loc); err == nil {
				visit(u, next, d)
			}
			u = next
		}
		t = segEnd
	}
}

// nextMidnight is the next local midnight after u at a fixed UTC offset.
func nextMidnight(u time.Time, off int) time.Time {
	f := u.In(time.FixedZone("", off))
	y, m, d := f.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, f.Location()).UTC()
}
