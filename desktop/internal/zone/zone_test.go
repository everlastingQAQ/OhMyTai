package zone

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
	_ "time/tzdata"

	"ohmytai/backend/activity/dayview"
)

func load(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// perSecond is the reference: the set of dates dayview.Today gives for every
// second in [a, b), in order of first appearance.
func perSecond(a, b time.Time, loc *time.Location) []string {
	seen := map[string]bool{}
	out := []string{}
	for u := a; u.Before(b); u = u.Add(time.Second) {
		d, err := dayview.Today(u, loc)
		if err == nil && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// T-C1: the offset-segment walk equals per-second dayview.Today, including
// a clock moving back over midnight and a skipped day.
func TestDatesMatchPerSecond(t *testing.T) {
	cases := []struct {
		zone string
		a    string
		dur  time.Duration
		want []string
	}{
		// 2009-11-01 00:00 -02:30 is followed by 2009-10-31 23:01 -03:30 (README §4).
		{"America/St_Johns", "2009-11-01T02:20:00Z", 2 * time.Hour, []string{"2009-10-31", "2009-11-01"}},
		{"America/St_Johns", "2009-11-01T02:31:00Z", 20 * time.Minute, nil},
		{"Europe/Lisbon", "1992-09-26T22:00:00Z", 4 * time.Hour, nil},
		{"America/Sao_Paulo", "2018-11-03T23:00:00Z", 6 * time.Hour, nil},
		{"Pacific/Apia", "2011-12-29T08:00:00Z", 26 * time.Hour, nil}, // 2011-12-30 skipped
		{"America/New_York", "2025-03-09T03:00:00Z", 6 * time.Hour, nil},
		{"America/Havana", "2025-03-09T03:00:00Z", 4 * time.Hour, nil},
		{"Australia/Lord_Howe", "2025-04-05T13:00:00Z", 3 * time.Hour, nil},
		{"Asia/Shanghai", "2026-12-01T15:51:59Z", 15 * time.Minute, []string{"2026-12-01", "2026-12-02"}},
		{"UTC", "2026-12-01T23:56:45Z", 10*time.Minute + 15*time.Second, []string{"2026-12-01", "2026-12-02"}},
	}
	for _, c := range cases {
		loc := load(t, c.zone)
		a, _ := time.Parse(time.RFC3339, c.a)
		b := a.Add(c.dur)
		got, ref := Dates(a, b, loc), perSecond(a, b, loc)
		if !slices.Equal(got, ref) {
			t.Errorf("%s %s: got %v want %v", c.zone, c.a, got, ref)
		}
		if c.want != nil && !slices.Equal(got, c.want) {
			t.Errorf("%s %s: got %v want %v", c.zone, c.a, got, c.want)
		}
	}
	apia := load(t, "Pacific/Apia")
	a := time.Date(2011, 12, 29, 8, 0, 0, 0, time.UTC)
	if slices.Contains(Dates(a, a.Add(26*time.Hour), apia), "2011-12-30") {
		t.Error("skipped day reported")
	}
}

// T-Z1: looking an instant up in the run table equals dayview.Today.
func TestRunsLookupMatchesToday(t *testing.T) {
	zones := []string{"Asia/Shanghai", "UTC", "Australia/Lord_Howe", "America/St_Johns", "Europe/Lisbon",
		"America/Sao_Paulo", "America/New_York", "America/Havana", "Pacific/Apia", "Asia/Kolkata", "Pacific/Chatham", "Asia/Amman"}
	r := rand.New(rand.NewPCG(1, 2))
	for _, name := range zones {
		loc := load(t, name)
		for range 200 {
			now := time.Unix(r.Int64N(int64(2040-1980)*365*86400)+315532800, 0)
			tab := Runs(now.Add(-Span), now.Add(Span), loc)
			for range 50 {
				q := now.Add(time.Duration(r.Int64N(int64(2*Span/time.Second))-int64(Span/time.Second)) * time.Second)
				want, err := dayview.Today(q, loc)
				got := lookup(tab, q.Unix())
				if err != nil {
					continue
				}
				if got != want {
					t.Fatalf("%s %v: got %q want %q", name, q, got, want)
				}
			}
			for i := 1; i < len(tab); i++ {
				if tab[i].Start != tab[i-1].End || tab[i].Date == tab[i-1].Date {
					t.Fatalf("%s: runs not contiguous/merged %v", name, tab[i-1:i+1])
				}
			}
		}
	}
	// Keep Lisbon as a control. St_Johns below is the midnight rollback.
	lis := load(t, "Europe/Lisbon")
	tab := Runs(time.Date(1992, 9, 26, 20, 0, 0, 0, time.UTC), time.Date(1992, 9, 27, 4, 0, 0, 0, time.UTC), lis)
	mono := true
	for i := 1; i < len(tab); i++ {
		if tab[i].Date < tab[i-1].Date {
			mono = false
		}
	}
	ref := perSecond(time.Date(1992, 9, 26, 20, 0, 0, 0, time.UTC), time.Date(1992, 9, 27, 4, 0, 0, 0, time.UTC), lis)
	t.Logf("lisbon runs %v (monotonic=%v) ref %v", tab, mono, ref)
	sj := Runs(time.Date(2009, 11, 1, 2, 0, 0, 0, time.UTC), time.Date(2009, 11, 1, 4, 0, 0, 0, time.UTC), load(t, "America/St_Johns"))
	if len(sj) < 3 || sj[1].Date != "2009-11-01" || sj[2].Date != "2009-10-31" {
		t.Fatalf("St_Johns back over midnight: %v", sj)
	}
}

func lookup(tab []Run, s int64) string {
	for _, r := range tab {
		if s >= r.Start && s < r.End {
			return r.Date
		}
	}
	return ""
}

// The 340 §5.3 example: Shanghai, 2026-12-18 10:00 = 1797559200.
func TestProtocolExampleTable(t *testing.T) {
	p := Fixed(load(t, "Asia/Shanghai"))
	tab := p.TableAt(time.Unix(1797559200, 0))
	want := []Run{{1797429600, 1797436800, "2026-12-16"}, {1797436800, 1797523200, "2026-12-17"},
		{1797523200, 1797609600, "2026-12-18"}, {1797609600, 1797688800, "2026-12-19"}}
	if tab.ZoneRev != 1 || tab.ValidFrom != 1797429600 || tab.ValidUntil != 1797688800 || !slices.Equal(tab.Runs, want) {
		t.Fatalf("%+v", tab)
	}
}

func TestCheckBumpsRevOnlyOnChange(t *testing.T) {
	fp, loc := "a", load(t, "Asia/Shanghai")
	p := New(func() (string, *time.Location, error) { return fp, loc, nil })
	var seen []uint64
	p.OnChange(func(r uint64) { seen = append(seen, r) })
	if p.Check() {
		t.Fatal("no change expected")
	}
	fp, loc = "b", load(t, "America/New_York")
	if !p.Check() {
		t.Fatal("change expected")
	}
	l, rev := p.Current()
	if rev != 2 || l.String() != "America/New_York" || !slices.Equal(seen, []uint64{2}) {
		t.Fatal(rev, l, seen)
	}
}

func TestWindowsTableLoads(t *testing.T) {
	if len(windowsZones) < 130 {
		t.Fatal(len(windowsZones))
	}
	for k, v := range windowsZones {
		if _, err := time.LoadLocation(v); err != nil {
			t.Errorf("%s -> %s: %v", k, v, err)
		}
	}
}

func TestInitialFallbackAndEmptyFingerprint(t *testing.T) {
	var loc *time.Location
	p := New(func() (string, *time.Location, error) { return "", loc, nil })
	if !p.Fallback() {
		t.Fatal("nil location accepted")
	}
	loc = time.UTC
	if !p.Check() || p.Fallback() {
		t.Fatal("initial rule not installed")
	}
	if l, r := p.Current(); l != time.UTC || r != 2 {
		t.Fatal(l, r)
	}
	loc = nil
	if !p.Check() || !p.Fallback() {
		t.Fatal("fallback missed")
	}
	loc = time.UTC
	if !p.Check() || p.Fallback() {
		t.Fatal("recovery missed")
	}
	if _, r := p.Current(); r != 2 {
		t.Fatal("unchanged rule advanced", r)
	}
}
