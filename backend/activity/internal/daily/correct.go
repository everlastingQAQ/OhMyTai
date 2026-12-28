package daily

import (
	"ohmytai/backend/activity/correction"
	"ohmytai/backend/activity/internal/span"
)

// The one place where corrections by hand meet what was recorded. It comes
// after the idle rules, which judge the record as it is, and before anything
// is added up: a day and the totals of all history pass through Corrected.

// Corrected cuts the counted time r of id as o has it: each piece stays, goes
// to another app, or is taken out (used false). Time given to another app has
// no website.
func Corrected(o correction.Overlay, r span.Range, id span.Identity, piece func(r span.Range, id span.Identity, used bool)) {
	o.Split(r.Start, r.End, id.App, func(start, end int64, part *correction.Part) {
		at := span.Range{Start: start, End: end}
		switch {
		case part == nil:
			piece(at, id, true)
		case part.App == "":
			piece(at, span.Identity{}, false)
		default:
			piece(at, span.Identity{App: part.App, Category: span.Category(part.Category)}, true)
		}
	})
}

// Correct lays o over the day. Only counted time changes; what is taken out
// reads as time nothing is known of.
func (s *Snapshot) Correct(o correction.Overlay) {
	if o.Empty() {
		return
	}
	parts := make([]portion, 0, len(s.parts))
	for _, p := range s.parts {
		if !p.reason.Counted() {
			parts = append(parts, p)
			continue
		}
		Corrected(o, p.Range, p.id, func(r span.Range, id span.Identity, used bool) {
			q := portion{Range: r, reason: p.reason, id: id}
			if !used {
				q.reason = ReasonUnobserved
				s.taken = append(s.taken, removed{r, p.id.App})
			}
			parts = append(parts, q)
		})
	}
	s.parts = parts
}

// Corrected are the parts of o within the day. A day has a window for each
// offset, so a correction across a clock change is met twice: it is one part.
func (s Snapshot) Corrected(o correction.Overlay) []correction.Part {
	if o.Empty() {
		return nil
	}
	var out []correction.Part
	for _, w := range DayWindows(s.date, s.date.Location()) {
		for _, p := range o.Between(w.Start, w.End) {
			if n := len(out); n > 0 && out[n-1].ID == p.ID && out[n-1].End == p.Start {
				out[n-1].End = p.End
				continue
			}
			out = append(out, p)
		}
	}
	// What was taken and the parts are both in order of time and apart, so one
	// walk over the two is enough.
	first := 0
	for i := range out {
		if out[i].App != "" {
			continue
		}
		for first < len(s.taken) && s.taken[first].End <= out[i].Start {
			first++
		}
		out[i].Was = mostTaken(s.taken[first:], out[i].Start, out[i].End)
	}
	return out
}

// removed is counted time that a correction took out, as it was recorded.
type removed struct {
	span.Range
	app string
}

// mostTaken is the app that most of the time taken out of [start, end) was, or
// "" where none of it had counted. Of equals, the one recorded first. taken is
// in order of time, from the first that reaches past start.
func mostTaken(taken []removed, start, end int64) string {
	seconds := map[string]int64{}
	var most string
	for _, r := range taken {
		if r.Start >= end {
			break
		}
		if n := min(end, r.End) - max(start, r.Start); n > 0 {
			seconds[r.app] += n
			if seconds[r.app] > seconds[most] {
				most = r.app
			}
		}
	}
	return most
}
