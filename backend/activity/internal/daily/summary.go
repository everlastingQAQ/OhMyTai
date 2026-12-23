package daily

import (
	"time"

	"ohmytai/backend/activity/internal/span"
)

type Summary struct {
	Date            string
	TotalSeconds    int64
	HourlySeconds   [24]int64
	CategorySeconds map[span.Category]int64
	Timeline        []Interval
}

type Interval struct {
	Start, End  time.Time
	App, Domain string
	Category    span.Category
}

func (s Snapshot) Summary() Summary {
	loc := s.date.Location()
	report := Summary{Date: s.date.Format(time.DateOnly), CategorySeconds: make(map[span.Category]int64), Timeline: []Interval{}}
	for _, p := range s.parts {
		if !p.reason.Counted() {
			continue
		}
		n := p.End - p.Start
		report.TotalSeconds += n
		report.CategorySeconds[p.id.Category] += n
		v := Interval{
			Start: time.Unix(p.Start, 0).In(loc), End: time.Unix(p.End, 0).In(loc),
			App: p.id.App, Domain: p.id.Domain, Category: p.id.Category,
		}
		bucket(&report.HourlySeconds, v)
		report.addInterval(v)
	}
	return report
}

func (r *Summary) addInterval(v Interval) {
	if n := len(r.Timeline); n > 0 {
		last := &r.Timeline[n-1]
		if last.End.Equal(v.Start) && last.App == v.App && last.Domain == v.Domain && last.Category == v.Category {
			last.End = v.End
			return
		}
	}
	r.Timeline = append(r.Timeline, v)
}
