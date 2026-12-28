package pause

import (
	"ohmytai/desktop/internal/lang"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func in(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func at(t *testing.T, loc *time.Location, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestChoices(t *testing.T) {
	sh := in(t, "Asia/Shanghai")
	now := at(t, sh, "2026-12-24 17:33:20")
	for c, want := range map[Choice]struct{ end, label string }{
		HalfHour: {"2026-12-24 18:03:20", "18:03"},
		Hour:     {"2026-12-24 18:33:20", "18:33"},
		Tomorrow: {"2026-12-25 00:00:00", "明天"},
	} {
		e, ok := New(c, now, sh)
		if !ok {
			t.Fatalf("%s: no end", c)
		}
		end, v := e.Check(now, sh)
		if v != Waiting || !end.Equal(at(t, sh, want.end)) || e.Label(now, sh, lang.ZH) != want.label {
			t.Errorf("%s: %v %v %q", c, end.In(sh), v, e.Label(now, sh, lang.ZH))
		}
		if _, v := e.Check(end.Add(-time.Second), sh); v != Waiting {
			t.Errorf("%s ends early", c)
		}
		for _, late := range []time.Duration{0, time.Hour, 90 * 24 * time.Hour} {
			if _, v := e.Check(end.Add(late), sh); v != Passed {
				t.Errorf("%s: %v after its end: %v", c, late, v)
			}
		}
	}
	if _, ok := New(Open, now, sh); ok || !Open.Valid() || Choice("2h").Valid() {
		t.Error("open has no end; unknown choices are invalid")
	}
}

// The start of a day is what the day views take it to be, also where the clock
// is put forward or back at midnight.
func TestTomorrowAtOddMidnights(t *testing.T) {
	for _, c := range []struct{ zone, now, end string }{
		// Chile puts the clock forward from 24:00 to 01:00.
		{"America/Santiago", "2026-09-05 12:00:00", "2026-09-06T01:00:00-03:00"},
		// Lebanon likewise.
		{"Asia/Beirut", "2026-03-28 12:00:00", "2026-03-29T01:00:00+03:00"},
		{"Europe/Berlin", "2026-03-28 23:59:59", "2026-03-29T00:00:00+01:00"},
	} {
		loc := in(t, c.zone)
		now := at(t, loc, c.now)
		e, _ := New(Tomorrow, now, loc)
		end, v := e.Check(now, loc)
		if v != Waiting || end.In(loc).Format(time.RFC3339) != c.end {
			t.Errorf("%s: %s %v", c.zone, end.In(loc).Format(time.RFC3339), v)
		}
	}
	// A date the zone skips altogether: the next one that there is.
	apia := in(t, "Pacific/Apia")
	now := at(t, apia, "2011-12-29 12:00:00")
	e, _ := New(Tomorrow, now, apia)
	if end, v := e.Check(now, apia); v != Waiting || end.In(apia).Format(time.DateOnly) != "2011-12-31" {
		t.Errorf("skipped day: %v %v", end.In(apia), v)
	}
}

func TestZoneChange(t *testing.T) {
	sh, tokyo, london := in(t, "Asia/Shanghai"), in(t, "Asia/Tokyo"), in(t, "Europe/London")
	now := at(t, sh, "2026-12-24 23:00:00")
	// A moment stays that moment and is told on the new clock.
	e, _ := New(Hour, now, sh)
	if end, v := e.Check(now, london); v != Waiting || !end.Equal(now.Add(time.Hour)) || e.Label(now, london, lang.ZH) != "16:00" {
		t.Errorf("moment: %v %v %q", end, v, e.Label(now, london, lang.ZH))
	}
	// Tomorrow is the start of that date where the computer is now: later to
	// the west, and to the east it may already have passed.
	e, _ = New(Tomorrow, now, sh)
	if end, v := e.Check(now, london); v != Waiting || !end.Equal(at(t, london, "2026-12-25 00:00:00")) || e.Label(now, london, lang.ZH) != "明天" {
		t.Errorf("west: %v %v %q", end, v, e.Label(now, london, lang.ZH))
	}
	if end, v := e.Check(now, tokyo); v != Passed || !end.Equal(at(t, tokyo, "2026-12-25 00:00:00")) {
		t.Errorf("east: %v %v", end, v)
	}
	// Two days ahead by the new clock, it names the date.
	east, west := in(t, "Pacific/Kiritimati"), in(t, "Pacific/Pago_Pago")
	early := at(t, east, "2026-12-24 05:00:00")
	e, _ = New(Tomorrow, early, east)
	if got := e.Label(early, west, lang.ZH); got != "12月25日" {
		t.Errorf("label %q", got)
	}
}

func TestCorrectedClock(t *testing.T) {
	sh := in(t, "Asia/Shanghai")
	now := at(t, sh, "2026-12-24 12:00:00")
	for _, c := range []Choice{HalfHour, Hour, Tomorrow} {
		e, _ := New(c, now, sh)
		// A little back is a clock being set right.
		if _, v := e.Check(now.Add(-4*time.Minute), sh); v != Waiting {
			t.Errorf("%s: small step back: %v", c, v)
		}
		// Back to before the pause began: there is no telling what the end means.
		if _, v := e.Check(now.Add(-6*time.Minute), sh); v != Doubt || e.Label(now.Add(-6*time.Minute), sh, lang.ZH) != "" {
			t.Errorf("%s: set back: %v", c, v)
		}
		// Forward past the end is time gone by.
		if _, v := e.Check(now.Add(72*time.Hour), sh); v != Passed {
			t.Errorf("%s: set forward: %v", c, v)
		}
	}
}

func TestRecord(t *testing.T) {
	sh := in(t, "Asia/Shanghai")
	now := at(t, sh, "2026-12-24 12:00:00")
	for _, c := range []Choice{HalfHour, Tomorrow} {
		e, _ := New(c, now, sh)
		e.Rev, e.Consent = 7, "2026-12-01T09:00:00+08:00"
		got, err := Decode(e.Encode())
		if err != nil || got.Rev != 7 || got.Consent != e.Consent || got.Day != e.Day || !got.From.Equal(e.From) || !got.Until.Equal(e.Until) {
			t.Errorf("%s: %+v %v", c, got, err)
		}
	}
	good := `{"version":1,"rev":7,"consent":"c","from":100,"until":200}`
	if _, err := Decode([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"", "{", "null", `{}`,
		strings.Replace(good, `"version":1`, `"version":2`, 1),
		strings.Replace(good, `}`, `,"more":1}`, 1),
		strings.Replace(good, `"until":200`, `"until":99`, 1),
		strings.Replace(good, `"until":200`, `"until":-1`, 1),
		strings.Replace(good, `"until":200`, `"until":200,"day":"2026-12-25"`, 1),
		strings.Replace(good, `,"until":200`, ``, 1),
		strings.Replace(good, `"until":200`, `"day":"tomorrow"`, 1),
		strings.Replace(good, `"from":100`, `"from":0`, 1),
		good + strings.Repeat(" ", 1100),
	} {
		if _, err := Decode([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	// One that reads well but cannot be true.
	e := End{From: now, Until: now.Add(51 * time.Hour)}
	if _, v := e.Check(now, sh); v != Doubt {
		t.Errorf("too long: %v", v)
	}
	e = End{From: now, Day: "2027-02-01"}
	if _, v := e.Check(now, sh); v != Doubt {
		t.Errorf("too far: %v", v)
	}
}

func TestReminder(t *testing.T) {
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	var r Reminder
	run := func(d time.Duration, open, inUse bool) (said []time.Time) {
		for end := now.Add(d); now.Before(end); {
			now = now.Add(time.Minute)
			if r.Tick(now, open, inUse) {
				said = append(said, now)
			}
		}
		return said
	}
	if got := run(2*time.Hour, true, true); got != nil {
		t.Fatalf("after two hours: %v", got)
	}
	// Away, locked or asleep does not count.
	if got := run(5*time.Hour, true, false); got != nil {
		t.Fatalf("away: %v", got)
	}
	if got := run(59*time.Minute, true, true); got != nil {
		t.Fatalf("before three hours of use: %v", got)
	}
	got := run(3*time.Minute, true, true)
	if len(got) != 1 {
		t.Fatalf("at three hours: %v", got)
	}
	first := got[0]
	got = run(72*time.Hour, true, true)
	if len(got) != 3 || got[0].Sub(first) < 24*time.Hour || got[1].Sub(got[0]) < 24*time.Hour {
		t.Fatalf("once a day: %v", got)
	}
	// A night's sleep is one tick, which counts for no more than its limit.
	r = Reminder{}
	r.Tick(now, true, true)
	if r.Tick(now.Add(10*time.Hour), true, true) {
		t.Fatal("sleep counted as use")
	}
	// A new pause starts counting anew, but not the day between two words.
	r = Reminder{Said: now}
	run(time.Minute, false, true)
	if got := run(5*time.Hour, true, true); got != nil {
		t.Fatalf("twice within a day: %v", got)
	}
	r = Reminder{}
	run(2*time.Hour, true, true)
	run(time.Minute, false, true)
	if got := run(2*time.Hour, true, true); got != nil {
		t.Fatalf("use of an earlier pause counted: %v", got)
	}
	// A clock set back does not count and does not speak again.
	r = Reminder{Said: now.Add(2 * time.Hour)}
	if got := run(4*time.Hour, true, true); got != nil {
		t.Fatalf("after setting back: %v", got)
	}
}

func TestLabelInEnglish(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 25, 15, 0, 0, 0, london)
	for _, x := range []struct {
		end  End
		at   time.Time
		want string
	}{
		{End{From: now, Until: now.Add(time.Hour)}, now, "16:00"},
		{End{From: now, Day: "2026-12-26"}, now, "tomorrow"},
		{End{From: now, Day: "2026-12-26"}, now.Add(-4 * time.Minute), "tomorrow"},
		{End{From: now.Add(-24 * time.Hour), Day: "2026-12-26"}, now.Add(-24 * time.Hour), "Dec 26"},
	} {
		if got := x.end.Label(x.at, london, lang.EN); got != x.want {
			t.Errorf("%+v: %q, want %q", x.end, got, x.want)
		}
	}
}
