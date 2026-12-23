package daily

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"
	_ "time/tzdata"

	"ohmytai/backend/activity/internal/span"
)

func TestIdleAcrossMidnightBeforeClipping(t *testing.T) {
	midnight := time.Date(2026, 12, 1, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	m := midnight.Unix()
	prev, next := midnight.Add(-time.Second), midnight
	if r := DefaultIdle.evidence(DayWindows(next, next.Location())); r.Start != m-300 || r.End != m+86400+300 {
		t.Fatal("missing idle evidence margins")
	}
	rows := []span.Span{
		must(span.Foreground(span.Range{Start: m - 180, End: m}, span.Idle, span.Identity{App: "Editor", Category: span.Work})),
		must(span.Foreground(span.Range{Start: m, End: m + 119}, span.Idle, span.Identity{App: "Browser", Category: span.Study})),
	}
	if load(t, prev, rows).Summary().TotalSeconds != 180 || load(t, next, rows).Summary().TotalSeconds != 119 {
		t.Fatal("299 seconds must be retained across the date boundary")
	}
	withStop := append(slices.Clone(rows), must(span.Stopped(span.Range{Start: m + 119, End: m + 120}, span.Excluded)))
	if load(t, prev, withStop).Summary().TotalSeconds != 180 || load(t, next, withStop).Summary().TotalSeconds != 119 {
		t.Fatal("exclusion continued the idle run")
	}
	rows = append(rows, must(span.Background(span.Range{Start: m + 119, End: m + 120})))
	original := slices.Clone(rows)
	if load(t, prev, rows).Summary().TotalSeconds != 0 || load(t, next, rows).Summary().TotalSeconds != 0 {
		t.Fatal("300 seconds must be deducted on both days")
	}
	before, after := load(t, prev, rows).Details(), load(t, next, rows).Details()
	if len(before) != 2 || before[1].Reason != ReasonDeductedIdle || len(after) != 3 ||
		after[0].Reason != ReasonDeductedIdle || after[1].Reason != ReasonBackground || after[2].Reason != ReasonUnobserved {
		t.Fatalf("wrong reasons: %v %v", before, after)
	}
	if !slices.Equal(rows, original) {
		t.Fatal("queries modified stored spans")
	}
}

func TestDayViewsAndAnonymousDetails(t *testing.T) {
	date := time.Unix(0, 0).UTC()
	rows := []span.Span{
		must(span.Foreground(span.Range{Start: 3570, End: 3600}, span.Active, span.Identity{App: "A", Domain: "learn.example", Category: span.Study})),
		must(span.Foreground(span.Range{Start: 3600, End: 3630}, span.Video, span.Identity{App: "A", Domain: "learn.example", Category: span.Study})),
		must(span.Foreground(span.Range{Start: 3630, End: 3690}, span.Video, span.Identity{App: "B", Domain: "learn.example", Category: span.Study})),
		must(span.Foreground(span.Range{Start: 3690, End: 3810}, span.Active, span.Identity{App: "Editor", Category: span.Work})),
		must(span.Stopped(span.Range{Start: 3811, End: 3820}, span.Unknown)),
	}
	day := load(t, date, rows)
	summary := day.Summary()
	unified, err := day.Ranking(Unified)
	if err != nil {
		t.Fatal(err)
	}
	apps, err := day.Ranking(AppsOnly)
	if err != nil {
		t.Fatal(err)
	}
	if summary.TotalSeconds != 240 || summary.HourlySeconds[0] != 30 || summary.HourlySeconds[1] != 210 ||
		!maps.Equal(summary.CategorySeconds, map[span.Category]int64{span.Study: 120, span.Work: 120}) ||
		len(summary.Timeline) != 3 || summary.Timeline[0].End.Unix() != 3630 {
		t.Fatalf("different accounting: %+v", summary)
	}
	if !slices.Equal(unified, []Usage{{Target{"app", "Editor"}, 120}, {Target{"site", "learn.example"}, 120}}) ||
		!slices.Equal(apps, []Usage{{Target{"app", "Editor"}, 120}, {Target{"app", "A"}, 60}, {Target{"app", "B"}, 60}}) {
		t.Fatalf("unexpected rankings: %v %v", unified, apps)
	}
	details := day.Details()
	var counted, total int64
	var reasons []Reason
	for _, d := range details {
		n := d.End.Unix() - d.Start.Unix()
		total += n
		if d.Reason.Counted() {
			counted += n
		}
		reasons = append(reasons, d.Reason)
	}
	want := []Reason{ReasonUnobserved, ReasonActive, ReasonVideo, ReasonActive, ReasonUnobserved, ReasonUnknown, ReasonUnobserved}
	if total != 86400 || counted != summary.TotalSeconds || !slices.Equal(reasons, want) {
		t.Fatalf("inconsistent anonymous details: %v", details)
	}
}

func TestIdleThroughInterveningDate(t *testing.T) {
	// St John's spent a minute on November 7, then returned to November 6.
	// That minute contributes to the idle clock but cannot appear on the 6th.
	loc, err := time.LoadLocation("America/St_Johns")
	if err != nil {
		t.Fatal(err)
	}
	change := time.Date(2010, 11, 7, 2, 31, 0, 0, time.UTC).Unix()
	date := time.Unix(change, 0).In(loc)
	windows := DayWindows(date, loc)
	if len(windows) != 2 || windows[0].End != change-60 || windows[1].Start != change ||
		windows[0].Offset != -9000 || windows[1].Offset != -12600 {
		t.Fatalf("wrong gap or offset: %v", windows)
	}
	rows := []span.Span{
		must(span.Foreground(span.Range{Start: change - 90, End: change - 60}, span.Idle, span.Identity{App: "A", Category: span.Work})),
		must(span.Background(span.Range{Start: change - 60, End: change})),
		must(span.Foreground(span.Range{Start: change, End: change + 210}, span.Idle, span.Identity{App: "A", Category: span.Work})),
	}
	sixth := load(t, date, rows)
	if r := sixth.Summary(); r.TotalSeconds != 0 {
		t.Fatalf("counted %d seconds after clipping too early", r.TotalSeconds)
	}
	d := sixth.Details()
	if len(d) != 4 || d[1].Reason != ReasonDeductedIdle || d[2].Reason != ReasonDeductedIdle ||
		d[1].End.Unix() != change-60 || d[2].Start.Unix() != change {
		t.Fatalf("incorrect disjoint day: %v", d)
	}
}

func TestSkippedCalendarDate(t *testing.T) {
	loc, err := time.LoadLocation("Pacific/Apia")
	if err != nil {
		t.Fatal(err)
	}
	// Preserve the requested calendar fields even when no local instant exists.
	date := time.Date(2011, 12, 30, 0, 0, 0, 0, time.UTC)
	if windows := DayWindows(date, loc); len(windows) != 0 {
		t.Fatalf("skipped date has windows: %v", windows)
	}
}

func TestCivilDayOffsets(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		month           time.Month
		day             int
		hours, one, two int64
	}{
		{time.March, 8, 23, 1, 0},
		{time.November, 1, 25, 2, 1},
	} {
		date := time.Date(2026, tc.month, tc.day, 0, 0, 0, 0, loc)

		start, mid, end := date.Unix(), date.Add(12*time.Hour).Unix(), date.AddDate(0, 0, 1).Unix()
		rows := []span.Span{
			must(span.Foreground(span.Range{Start: start, End: mid}, span.Active, span.Identity{App: "A", Category: span.Other})),
			must(span.Foreground(span.Range{Start: mid, End: end}, span.Active, span.Identity{App: "A", Category: span.Other})),
		}
		day := load(t, date, rows)
		r := day.Summary()
		d := day.Details()
		if r.TotalSeconds != tc.hours*3600 || r.HourlySeconds[1] != tc.one*3600 || r.HourlySeconds[2] != tc.two*3600 ||
			len(r.Timeline) != 1 || len(d) != 1 || d[0].Start.Unix() != start || d[0].End.Unix() != end {
			t.Fatalf("wrong local day %v: %+v %v", date, r, d)
		}
	}
}

func must(v span.Span, err error) span.Span {
	if err != nil {
		panic(err)
	}
	return v
}

type reader struct {
	rows  []span.Span
	reads []span.Range
	err   error
}

func (r *reader) Intersect(ctx context.Context, w span.Range) ([]span.Span, error) {
	r.reads = append(r.reads, w)
	return r.rows, r.err
}

func load(t *testing.T, date time.Time, rows []span.Span) Snapshot {
	t.Helper()
	r := &reader{rows: rows}
	got, err := Load(t.Context(), r, date, DefaultIdle)
	if err != nil || len(r.reads) != 1 {
		t.Fatalf("reads %v, error %v", r.reads, err)
	}
	return got
}

func TestSingleReadAndSnapshotOwnership(t *testing.T) {
	date := time.Unix(0, 0).UTC()
	v := must(span.Foreground(span.Range{Start: 0, End: 299}, span.Idle, span.Identity{App: "Editor", Category: span.Work}))
	r := &reader{rows: []span.Span{v}}
	d, err := Load(t.Context(), r, date, DefaultIdle)
	if err != nil {
		t.Fatal(err)
	}
	r.rows = append(r.rows, must(span.Background(span.Range{Start: 299, End: 300})))
	for range 2 {
		summary := d.Summary()
		if summary.TotalSeconds != 299 || summary.Timeline[0].App != "Editor" || summary.CategorySeconds[span.Work] != 299 {
			t.Fatal("unstable summary")
		}
		clear(summary.CategorySeconds)
		clear(summary.Timeline)
		for _, view := range []View{Unified, AppsOnly} {
			rank, err := d.Ranking(view)
			if err != nil || len(rank) != 1 || rank[0].Seconds != 299 {
				t.Fatal(rank, err)
			}
			clear(rank)
		}
		details := d.Details()
		if details[0].Reason != ReasonShortIdle || details[0].End.Unix() != 299 {
			t.Fatal(details)
		}
		clear(details)
	}
	if bad, err := d.Ranking(View(255)); bad != nil || err != ErrView {
		t.Fatal("invalid ranking view accepted")
	}
	if !slices.Equal(r.reads, []span.Range{{Start: -300, End: 86700}}) {
		t.Fatalf("wrong read plan %v", r.reads)
	}
	updated, err := Load(t.Context(), r, date, DefaultIdle)
	if err != nil || updated.Summary().TotalSeconds != 0 || updated.Details()[0].Reason != ReasonDeductedIdle {
		t.Fatal("new evidence was ignored")
	}
	for _, p := range updated.parts {
		if p.id != (span.Identity{}) {
			t.Fatal("non-counted identity retained")
		}
	}
	longer, err := Load(t.Context(), r, date, 600)
	if err != nil || longer.Summary().TotalSeconds != 299 || r.reads[2] != (span.Range{Start: -600, End: 87000}) {
		t.Fatal("threshold and read plan diverged")
	}
	r.err = context.Canceled
	if bad, err := Load(t.Context(), r, date, DefaultIdle); err != context.Canceled || bad.parts != nil || !bad.date.IsZero() {
		t.Fatal("partial snapshot on error")
	}
}

func TestNoWindowDoesNotRead(t *testing.T) {
	date := time.Date(2026, 12, 1, 12, 0, 0, 0, time.FixedZone("outside civil range", 72*3600))
	r := &reader{err: context.Canceled}
	if got, err := Load(t.Context(), r, date, DefaultIdle); err != nil || len(r.reads) != 0 || got.Details() != nil {
		t.Fatalf("absent day: %+v %v", got, err)
	}
}

func TestStopReasonsAreAnonymous(t *testing.T) {
	causes := []span.StopCause{span.LegacyStop, span.Unknown, span.Locked, span.Sleeping, span.Excluded, span.Paused}
	want := []Reason{ReasonLegacyStop, ReasonUnknown, ReasonLocked, ReasonSleeping, ReasonExcluded, ReasonPaused}
	var rows []span.Span
	for i, cause := range causes {
		rows = append(rows, must(span.Stopped(span.Range{Start: int64(i), End: int64(i + 1)}, cause)))
	}
	day := load(t, time.Unix(0, 0).UTC(), rows)
	if day.Summary().TotalSeconds != 0 {
		t.Fatal("counted a stop")
	}
	details := day.Details()
	if len(details) != len(want)+1 {
		t.Fatal(details)
	}
	for i, r := range want {
		if details[i].Reason != r || details[i].Reason.Counted() || day.parts[i].id != (span.Identity{}) {
			t.Fatal(details[i])
		}
	}
}
