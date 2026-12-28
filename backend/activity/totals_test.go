package activity

import (
	"context"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"
)

// Added up piece by piece, whatever the size of the pieces, every app has
// what its days have together, idle time taken off alike.
func TestTotalsAgreeWithTheDays(t *testing.T) {
	apps := []string{"a", "b", "c"}
	rules := Rules{Apps: map[string]Rule{"a": {Category: Work}, "b": {Category: Study}, "c": {}}}
	s, err := Open(filepath.Join(t.TempDir(), "totals.db"), rules)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rng := rand.New(rand.NewPCG(5, 9))
	at := time.Date(2026, 3, 1, 22, 0, 0, 0, time.UTC)
	states := []State{Active, Active, Idle, Idle, Idle, ForegroundVideo, BackgroundAudio}
	var events []Event
	for range 1500 {
		n := time.Duration(1+rng.IntN(250)) * time.Second
		e := Event{Start: at, End: at.Add(n), App: apps[rng.IntN(len(apps))], State: states[rng.IntN(len(states))]}
		if e.State == BackgroundAudio {
			e.App = ""
		}
		events = append(events, e)
		at = at.Add(n)
		if rng.IntN(5) == 0 {
			at = at.Add(time.Duration(rng.IntN(4000)) * time.Second)
		}
	}
	if err := s.Record(context.Background(), events...); err != nil {
		t.Fatal(err)
	}
	want := map[AppKey]int64{}
	for day := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC); !day.After(at); day = day.AddDate(0, 0, 1) {
		r, err := s.Day(context.Background(), day, AppsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range r.Timeline {
			want[AppKey{v.App, v.Category}] += v.End.Unix() - v.Start.Unix()
		}
	}
	for _, piece := range []int{1, 2, 3, 7, 64, 1499, 1500, 1501, 100000} {
		got := map[AppKey]int64{}
		pieces := 0
		for from, done := TotalsFrom, false; !done; pieces++ {
			var err error
			if from, done, err = s.Totals(context.Background(), from, piece, got); err != nil || pieces > 2000 {
				t.Fatal(piece, pieces, err)
			}
		}
		if !maps.Equal(got, want) {
			t.Fatal("pieces of", piece, "give", got, "the days", want)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := s.Totals(ctx, TotalsFrom, 10, map[AppKey]int64{}); err == nil {
		t.Fatal("read after being given up")
	}
}
