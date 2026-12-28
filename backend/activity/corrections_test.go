package activity_test

import (
	"cmp"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	a "ohmytai/backend/activity"
	"ohmytai/backend/activity/correction"
	"ohmytai/backend/activity/dayview"
)

// What one counted second is shown as.
type second struct {
	app, domain string
	category    a.Category
}

// history is a random record around a local midnight or clock change.
type history struct {
	from, to time.Time
	dates    []time.Time // every local day the record touches, at noon
}

func randomHistory(t *testing.T, s *a.Store, r *rand.Rand, middle time.Time) history {
	t.Helper()
	states := []a.State{
		a.Active, a.Active, a.Active, a.Active, a.Idle, a.Idle, a.ForegroundVideo,
		a.BackgroundAudio, a.Unknown, a.Locked, a.Sleeping, a.Paused,
	}
	start := middle.Add(-90 * time.Minute)
	at := start.Add(time.Duration(r.IntN(600)) * time.Second)
	var events []a.Event
	for at.Before(middle.Add(90 * time.Minute)) {
		e := a.Event{Start: at, End: at.Add(time.Duration(1+r.IntN(300)) * time.Second), State: states[r.IntN(len(states))]}
		switch e.State {
		case a.Active, a.Idle, a.ForegroundVideo:
			e.App = "Editor"
			if r.IntN(2) == 0 {
				e.App = "Browser"
				if r.IntN(3) > 0 {
					e.Domain = []string{"learn.example", "video.example"}[r.IntN(2)]
				}
			}
			e.Muted = e.State == a.ForegroundVideo
		}
		events = append(events, e)
		at = e.End
		if r.IntN(10) == 0 {
			at = at.Add(time.Duration(r.IntN(900)) * time.Second)
		}
	}
	record(t, s, events...)
	h := history{from: start, to: at}
	for d := h.from; ; d = d.Add(time.Hour) {
		day := time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, d.Location())
		if !slices.ContainsFunc(h.dates, day.Equal) {
			h.dates = append(h.dates, day)
		}
		if d.After(h.to) {
			return h
		}
	}
}

// shown is every counted second of the history, checked against every view of
// each of its days, and against the totals of all history.
func shown(t *testing.T, s *a.Store, h history) map[int64]second {
	t.Helper()
	out := map[int64]second{}
	apps := map[a.AppKey]int64{}
	for _, date := range h.dates {
		d, err := s.ReadDay(t.Context(), date)
		if err != nil {
			t.Fatal(err)
		}
		var timeline, detailed, hourly, categories, ranked int64
		for _, v := range d.Unified.Timeline {
			for sec := v.Start.Unix(); sec < v.End.Unix(); sec++ {
				if _, twice := out[sec]; twice {
					t.Fatalf("second %d is counted twice", sec)
				}
				out[sec] = second{v.App, v.Domain, v.Category}
			}
			n := v.End.Unix() - v.Start.Unix()
			timeline += n
			apps[a.AppKey{App: v.App, Category: v.Category}] += n
		}
		for _, v := range d.Details {
			if v.Reason.Counted() {
				detailed += v.End.Unix() - v.Start.Unix()
			}
		}
		for _, n := range d.Unified.HourlySeconds {
			hourly += n
		}
		for _, n := range d.Unified.CategorySeconds {
			categories += n
		}
		for _, u := range d.AppsRanking {
			ranked += u.Seconds
		}
		total := d.Unified.TotalSeconds
		if timeline != total || detailed != total || hourly != total || categories != total || ranked != total {
			t.Fatalf("views of one day disagree: total %d, timeline %d, details %d, hours %d, categories %d, apps %d",
				total, timeline, detailed, hourly, categories, ranked)
		}
		view, err := dayview.ReadDay(t.Context(), s, date.Format(time.DateOnly), date.Location())
		if err != nil || view.Snapshot.Unified.TotalSeconds != total {
			t.Fatalf("day view has %d, store %d: %v", view.Snapshot.Unified.TotalSeconds, total, err)
		}
	}
	sums := map[a.AppKey]int64{}
	for from, done := a.TotalsFrom, false; !done; {
		var err error
		if from, done, err = s.Totals(t.Context(), from, 7, sums); err != nil {
			t.Fatal(err)
		}
	}
	if !maps.Equal(sums, apps) {
		t.Fatalf("totals of all history differ from the days:\n %v\n %v", sums, apps)
	}
	return out
}

func days(t *testing.T, s *a.Store, h history) []a.DaySnapshot {
	t.Helper()
	var out []a.DaySnapshot
	for _, date := range h.dates {
		d, err := s.ReadDay(t.Context(), date)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

func randomCorrection(r *rand.Rand, h history) correction.Correction {
	span := h.to.Unix() - h.from.Unix()
	start := h.from.Unix() - 200 + r.Int64N(span)
	end := start + 1 + r.Int64N([]int64{30, 600, 3600, span}[r.IntN(4)])
	c := correction.Correction{Start: start, End: end, Made: end}
	switch r.IntN(4) {
	case 0:
		c.App, c.Category = "Editor", "work"
	case 1:
		c.App, c.Category = "Browser", "other"
	case 2:
		c.App, c.Category = "Chat", "communication"
	}
	return c
}

// check compares what is shown with what was recorded, second by second,
// against the list applied in the plainest way.
func check(t *testing.T, recorded, got map[int64]second, l correction.List) {
	t.Helper()
	want := maps.Clone(recorded)
	for _, c := range l {
		for sec := c.Start; sec < c.End; sec++ {
			// The latest correction of a second starts again from the record.
			v, counted := recorded[sec]
			switch {
			case !counted:
			case c.App == "":
				delete(want, sec)
			case v.app == c.App:
				want[sec] = v
			default:
				want[sec] = second{app: c.App, category: a.Category(c.Category)}
			}
		}
	}
	if len(got) > len(recorded) {
		t.Fatalf("the total grew from %d to %d", len(recorded), len(got))
	}
	if !maps.Equal(want, got) {
		t.Fatalf("%d seconds shown, %d expected, after %+v", len(got), len(want), l)
	}
}

func TestCorrectionsOnRandomHistories(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	other, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	middles := []time.Time{
		time.Date(2026, 12, 2, 0, 0, 0, 0, morning.Location()), // midnight
		time.Date(2026, 3, 8, 2, 30, 0, 0, ny),                 // an hour is skipped
		time.Date(2026, 11, 1, 1, 30, 0, 0, ny),                // an hour comes twice
		time.Date(2026, 11, 1, 0, 0, 0, 0, ny),
	}
	for round := range 40 {
		r := rand.New(rand.NewPCG(436, uint64(round)))
		s := openStore(t, ":memory:", exampleRules())
		h := randomHistory(t, s, r, middles[round%len(middles)])
		recorded, before := shown(t, s, h), days(t, s, h)
		details := detailed(t, s, h)

		var l correction.List
		for range 1 + r.IntN(8) {
			next, _, err := l.Add(randomCorrection(r, h))
			if err != nil {
				t.Fatal(err)
			}
			l = next
			s.Correct(l.Overlay())
			check(t, recorded, shown(t, s, h), l)
		}
		// Another zone cuts the days elsewhere and shows the same seconds.
		elsewhere := history{from: h.from.In(other), to: h.to.In(other)}
		for d := range 4 {
			first := elsewhere.from.AddDate(0, 0, d-1)
			elsewhere.dates = append(elsewhere.dates, time.Date(first.Year(), first.Month(), first.Day(), 12, 0, 0, 0, other))
		}
		if !maps.Equal(shown(t, s, h), shown(t, s, elsewhere)) {
			t.Fatal("another zone shows other seconds")
		}
		// The record below, which recording itself reads, is as it was.
		if !reflect.DeepEqual(detailed(t, s, h), details) {
			t.Fatal("corrections changed what was recorded")
		}
		// Undone in any order, each step is the list that is left, and in the
		// end nothing has changed.
		for len(l) > 0 {
			next, _, err := l.Undo(l[r.IntN(len(l))].ID)
			if err != nil {
				t.Fatal(err)
			}
			l = next
			s.Correct(l.Overlay())
			check(t, recorded, shown(t, s, h), l)
		}
		if !reflect.DeepEqual(days(t, s, h), before) {
			t.Fatal("undoing everything does not give back what was")
		}
	}
}

func detailed(t *testing.T, s *a.Store, h history) [][]a.Detail {
	t.Helper()
	var out [][]a.Detail
	for _, date := range h.dates {
		d, err := s.DayDetails(t.Context(), date)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

// Seconds recorded after a correction was made are covered by it when they lie
// inside its stretch, and left alone when they do not.
func TestCorrectionCoversLateSecondsAndNoLaterOnes(t *testing.T) {
	s := openStore(t, ":memory:", exampleRules())
	record(t, s, event(0, 100, a.Active))
	l, _, err := correction.List(nil).Add(correction.Correction{Start: at(50).Unix(), End: at(200).Unix(), Made: at(200).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	version := s.Correct(l.Overlay())
	_, seen, err := s.ReadDayVersioned(t.Context(), morning)
	if err != nil || seen != version {
		t.Fatalf("a versioned read has version %d after %d: %v", seen, version, err)
	}
	checkDay(t, s, morning, a.Unified, 50)
	record(t, s, event(100, 260, a.Active))
	checkDay(t, s, morning, a.Unified, 110)
	d, err := s.ReadDay(t.Context(), morning)
	if err != nil {
		t.Fatal(err)
	}
	want := []correction.Part{{Start: at(50).Unix(), End: at(200).Unix(), ID: 1, Was: "Editor"}}
	if !reflect.DeepEqual(d.Corrected, want) {
		t.Fatalf("corrected parts %+v", d.Corrected)
	}
}

// The hour that is lived twice is two windows of one day; a correction across
// the change is still one part of it.
func TestCorrectionAcrossAClockChangeIsOnePart(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	s := openStore(t, ":memory:", a.Rules{Apps: map[string]a.Rule{"Editor": {Policy: a.Standard}}})
	from := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC) // 01:30 before the clocks go back
	record(t, s, a.Event{Start: from, End: from.Add(time.Hour), App: "Editor", State: a.Active})
	at := from.Unix()
	l, _, err := correction.List{}.Add(correction.Correction{Start: at + 600, End: at + 3000, Made: at + 7200})
	if err != nil {
		t.Fatal(err)
	}
	s.Correct(l.Overlay())
	d, err := s.ReadDay(t.Context(), time.Date(2026, 11, 1, 12, 0, 0, 0, loc))
	if err != nil {
		t.Fatal(err)
	}
	if want := []correction.Part{{Start: at + 600, End: at + 3000, ID: 1, Was: "Editor"}}; !slices.Equal(d.Corrected, want) {
		t.Fatalf("parts %+v", d.Corrected)
	}
}

// Time under any name of an app is already that app's: given to it, it keeps
// its website. Which names those are is the reader's to say.
func TestCorrectionLeavesTheAppsOwnTimeUnderItsOtherNames(t *testing.T) {
	s := openStore(t, ":memory:", a.Rules{Apps: map[string]a.Rule{"chrome": {Policy: a.Standard, Category: a.Study}}})
	record(t, s, a.Event{Start: at(0), End: at(3600), App: "chrome", Domain: "learn.example", State: a.Active})
	l, _, err := correction.List{}.Add(correction.Correction{Start: at(600).Unix(), End: at(3000).Unix(),
		App: "Google Chrome", Category: "study", Made: at(7200).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	sites := func() int64 {
		t.Helper()
		d, err := s.ReadDay(t.Context(), at(0))
		if err != nil {
			t.Fatal(err)
		}
		var n int64
		for _, v := range d.Unified.Timeline {
			if v.Domain == "learn.example" {
				n += v.End.Unix() - v.Start.Unix()
			}
		}
		return n
	}
	s.Correct(l.Overlay())
	if n := sites(); n != 1200 {
		t.Fatal("as another app's", n)
	}
	one := func(x, y string) bool {
		head := map[string]string{"chrome": "Google Chrome"}
		return cmp.Or(head[x], x) == cmp.Or(head[y], y)
	}
	s.Correct(l.Overlay().Treating(one))
	if n := sites(); n != 3600 {
		t.Fatal("as the app's own", n)
	}
	// Taking time out is not giving it to anyone.
	l, _, _ = l.Add(correction.Correction{Start: at(0).Unix(), End: at(60).Unix(), Made: at(7200).Unix()})
	s.Correct(l.Overlay().Treating(func(string, string) bool { return true }))
	if n := sites(); n != 3540 {
		t.Fatal("taken out", n)
	}
}

// A part taken out says which recorded app most of it was, so that the row it
// was cut from can be told apart from a neighbour.
func TestTakenPartSaysWhatMostOfItWas(t *testing.T) {
	s := openStore(t, ":memory:", a.Rules{Apps: map[string]a.Rule{"Editor": {Policy: a.Standard}, "Chat": {Policy: a.Standard}}})
	record(t, s, event(0, 100, a.Active), a.Event{Start: at(100), End: at(300), App: "Chat", State: a.Active})
	l, _, err := correction.List(nil).Add(correction.Correction{Start: at(50).Unix(), End: at(300).Unix(), Made: at(300).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	s.Correct(l.Overlay())
	d, err := s.ReadDay(t.Context(), morning)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Corrected) != 1 || d.Corrected[0].Was != "Chat" {
		t.Fatalf("parts %+v", d.Corrected)
	}
}

// Each part of a day says it for itself, however many there are: a use that
// reaches from one part into the next counts for both.
func TestEveryTakenPartSaysItsOwn(t *testing.T) {
	s := openStore(t, ":memory:", a.Rules{Apps: map[string]a.Rule{"Editor": {Policy: a.Standard}, "Chat": {Policy: a.Standard}}})
	record(t, s, event(0, 100, a.Active), a.Event{Start: at(100), End: at(300), App: "Chat", State: a.Active}, event(400, 500, a.Active))
	var l correction.List
	// Within the first use; from it into Chat; Chat alone; nothing recorded; the last use.
	for _, p := range [][2]int{{10, 20}, {90, 130}, {200, 210}, {320, 380}, {450, 460}} {
		var err error
		if l, _, err = l.Add(correction.Correction{Start: at(p[0]).Unix(), End: at(p[1]).Unix(), Made: at(600).Unix()}); err != nil {
			t.Fatal(err)
		}
	}
	s.Correct(l.Overlay())
	d, err := s.ReadDay(t.Context(), morning)
	if err != nil {
		t.Fatal(err)
	}
	var was []string
	for _, p := range d.Corrected {
		was = append(was, p.Was)
	}
	if want := []string{"Editor", "Chat", "Chat", "", "Editor"}; !slices.Equal(was, want) {
		t.Fatalf("was %q", was)
	}
}
