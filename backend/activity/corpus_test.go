package activity_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	a "ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
)

// Opt in to writing synthetic snapshots. Create each batch in a fresh
// directory so a second export cannot mix with stale fixtures.
func snapshotDir(t *testing.T, name string) string {
	t.Helper()
	root := os.Getenv("OHMYTAI_SNAPSHOT_DIR")
	if v2 := os.Getenv("OHMYTAI_DAYVIEW_DIR"); v2 != "" {
		if root != "" {
			t.Fatal("select a single snapshot format per run")
		}
		root = v2
	}
	if root == "" {
		return ""
	}
	if !filepath.IsAbs(root) {
		t.Fatal("snapshot directory must be absolute")
	}
	dir := filepath.Join(root, name)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readSample(t *testing.T, s *a.Store, date time.Time, dir, name string) a.DaySnapshot {
	t.Helper()
	var day a.DaySnapshot
	var payload any
	var err error
	if os.Getenv("OHMYTAI_DAYVIEW_DIR") != "" {
		var view dayview.Day
		view, err = dayview.ReadDay(t.Context(), s, date.Format(time.DateOnly), date.Location())
		day, payload = view.Snapshot, view
	} else {
		day, err = s.ReadDay(t.Context(), date)
		payload = day
	}
	if err != nil {
		t.Fatal(err)
	}
	if day.Unified.Date != date.Format(time.DateOnly) {
		t.Fatal("snapshot date differs from query")
	}
	if dir != "" {
		var data []byte
		if filepath.Base(dir) == "cases" {
			data, err = json.MarshalIndent(payload, "", "  ")
			data = append(data, '\n')
		} else {
			data, err = json.Marshal(payload)
		}
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name+"-"+day.Unified.Date+".json")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return day
}

// Preserve the seed, draw order and query instants of the original 100
// histories. Each pair of adjacent days shares a single in-memory database.
func TestSnapshotCorpus(t *testing.T) {
	dir := snapshotDir(t, "corpus")
	if dir == "" {
		t.Skip("set OHMYTAI_SNAPSHOT_DIR or OHMYTAI_DAYVIEW_DIR to export 200 snapshots")
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	zones := []*time.Location{ny, time.FixedZone("UTC+8", 8*3600), time.UTC}
	days := []struct {
		month time.Month
		day   int
	}{{time.March, 8}, {time.November, 1}, {time.December, 1}}
	rules := a.Rules{
		Apps: map[string]a.Rule{
			"Editor": {Category: a.Work}, "Browser": {}, "Chat": {Category: a.Communication},
			"Vault": {Policy: a.Exclude}, "Meter": {Policy: a.InputOnly},
			"Ａpp": {Category: a.Work}, "𝐀pp": {Category: a.Work}, "Notes.exe": {Category: a.Study},
		},
		Domains: map[string]a.Rule{
			"learn.example": {Category: a.Study}, "video.example": {Category: a.Entertainment},
			"bank.example": {Policy: a.Exclude}, "docs.example": {Category: a.Work, Policy: a.InputOnly},
		},
	}
	apps := []string{"Editor", "Browser", "Chat", "Vault", "Meter", "Ａpp", "𝐀pp", "Notes.exe"}
	domains := []string{"", "learn.example", "video.example", "bank.example", "www.bank.example", "docs.example", "other.example"}
	states := []a.State{a.Active, a.Active, a.Active, a.Idle, a.Idle, a.ForegroundVideo, a.BackgroundAudio, a.UnattendedAI, a.Locked, a.Sleeping, a.Paused, a.Unknown}
	r := rand.New(rand.NewPCG(325, 2))
	for h := range 100 {
		s, err := a.Open(":memory:", rules)
		if err != nil {
			t.Fatal(err)
		}
		zone := zones[h%len(zones)]
		d := days[(h/len(zones))%len(days)]
		base := time.Date(2026, d.month, d.day, 0, 0, 0, 0, zone).Add(-2 * time.Hour)
		for range 20 {
			batch := make([]a.Event, 1+r.IntN(20))
			for i := range batch {
				start := base.Add(time.Duration(r.IntN(28*3600)) * time.Second)
				e := a.Event{Start: start, End: start.Add(time.Duration(1+r.IntN(3600)) * time.Second), State: states[r.IntN(len(states))]}
				switch e.State {
				case a.Active, a.Idle, a.ForegroundVideo:
					e.App = apps[r.IntN(len(apps))]
					if e.App == "Browser" {
						e.Domain = domains[r.IntN(len(domains))]
					}
				}
				batch[i] = e
			}
			record(t, s, batch...)
		}
		for i, hour := range []time.Duration{14, 38} {
			readSample(t, s, base.Add(hour*time.Hour), dir, fmt.Sprintf("%03d", 2*h+i))
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSnapshotCases(t *testing.T) {
	dir := snapshotDir(t, "cases")
	const wide, bold = "Ａpp", "𝐀pp" // U+FF21 precedes U+1D400 in Go.
	rules := a.Rules{
		Apps: map[string]a.Rule{
			"Inkbird Lab": {Category: a.Work}, "Amber Orbit": {}, "Blue Orbit": {}, "Beacon Notes": {Category: a.Communication},
			"Vault": {Policy: a.Exclude}, wide: {Category: a.Work}, bold: {Category: a.Work}, "Reader": {Category: a.Study},
		},
		Domains: map[string]a.Rule{
			"learn.example": {Category: a.Study}, "www.learn.example": {Category: a.Study}, "watch.example": {Category: a.Entertainment},
			"a.example": {}, "b.example": {},
		},
	}
	s := openStore(t, ":memory:", rules)
	zone := time.FixedZone("UTC+8", 8*3600)
	atMinute := func(day, minute int) time.Time { return time.Date(2026, 12, day, 0, minute, 0, 0, zone) }
	eventAt := func(day, from, to int, state a.State, app, domain string) a.Event {
		return a.Event{Start: atMinute(day, from), End: atMinute(day, to), State: state, App: app, Domain: domain}
	}

	// Reconstruct the published nonempty and empty examples from observations.
	short := eventAt(1, 540, 545, a.Idle, "Inkbird Lab", "")
	short.End = short.End.Add(-time.Second)
	record(t, s,
		eventAt(1, 520, 540, a.Active, "Inkbird Lab", ""), short,
		eventAt(1, 545, 575, a.Active, "Blue Orbit", "learn.example"),
		eventAt(1, 575, 585, a.Active, "Amber Orbit", "learn.example"),
		eventAt(1, 585, 590, a.Idle, "Amber Orbit", ""),
		eventAt(1, 590, 600, a.BackgroundAudio, "", ""),
		eventAt(1, 600, 660, a.Active, "Inkbird Lab", ""),
		eventAt(1, 621, 626, a.Paused, "", ""),
		eventAt(1, 660, 675, a.Active, "Beacon Notes", ""),
		eventAt(1, 675, 680, a.Active, "Vault", ""),
		eventAt(1, 680, 690, a.Unknown, "", ""),
		eventAt(1, 690, 750, a.Locked, "", ""),
		eventAt(1, 792, 822, a.ForegroundVideo, "Amber Orbit", "watch.example"),
		eventAt(1, 822, 829, a.Active, "Amber Orbit", ""),
		eventAt(1, 840, 930, a.Active, "Inkbird Lab", ""),
		eventAt(1, 930, 960, a.Sleeping, "", ""),
	)
	record(t, s,
		eventAt(3, 540, 550, a.Active, bold, ""),
		eventAt(3, 550, 560, a.Active, wide, ""),
		eventAt(3, 560, 565, a.Active, "Beacon Notes", ""),
		// Removing Study creates a new Work tie in AppsRanking.
		eventAt(4, 540, 550, a.Active, wide, ""),
		eventAt(4, 550, 560, a.Active, bold, ""),
		eventAt(4, 560, 570, a.Active, bold, "learn.example"),
		// The same change in the unified site ranking.
		eventAt(5, 540, 550, a.Active, wide, "a.example"),
		eventAt(5, 550, 560, a.Active, bold, "b.example"),
		eventAt(5, 560, 570, a.Active, "Reader", "b.example"),
		eventAt(6, 540, 550, a.Active, "Blue Orbit", "learn.example"),
		eventAt(6, 550, 570, a.Active, "Blue Orbit", "WWW.LEARN.EXAMPLE."),
		eventAt(7, 1435, 1470, a.Active, "Inkbird Lab", ""),
	)
	for i, tc := range []struct {
		name    string
		seconds int64
	}{
		{"day", 15719}, {"empty", 0}, {"tie", 1500}, {"filtered-apps", 1800},
		{"filtered-sites", 1800}, {"www", 1800}, {"midnight", 300}, {"midnight", 1800},
	} {
		day := readSample(t, s, atMinute(i+1, 720), dir, tc.name)
		if day.Unified.TotalSeconds != tc.seconds {
			t.Fatalf("%s: got %d seconds", tc.name, day.Unified.TotalSeconds)
		}
		switch tc.name {
		case "tie":
			for _, rank := range [][]a.Usage{day.Unified.Ranking, day.AppsRanking} {
				if len(rank) != 3 || rank[0].Name != wide || rank[1].Name != bold || rank[0].Seconds != 600 || rank[1].Seconds != 600 {
					t.Fatal("missing code point tie")
				}
			}
		case "filtered-apps", "filtered-sites":
			rank := day.AppsRanking
			if tc.name == "filtered-sites" {
				rank = day.Unified.Ranking
			}
			if len(rank) != 2 || rank[0].Seconds != 1200 || rank[1].Seconds != 600 || rank[0].Name <= rank[1].Name {
				t.Fatal("missing unequal unfiltered ranking")
			}
			work := make(map[string]int64)
			for _, interval := range day.Unified.Timeline {
				if interval.Category == a.Work {
					name := interval.App
					if tc.name == "filtered-sites" {
						name = interval.Domain
					}
					work[name] += interval.End.Unix() - interval.Start.Unix()
				}
			}
			if len(work) != 2 || work[rank[0].Name] != 600 || work[rank[1].Name] != 600 {
				t.Fatal("missing Work tie after filtering")
			}
		case "www":
			if rank := day.Unified.Ranking; len(rank) != 2 || rank[0].Name != "www.learn.example" || rank[1].Name != "learn.example" {
				t.Fatal("www host lost")
			}
		}
	}
}
