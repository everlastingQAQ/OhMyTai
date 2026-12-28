package collector_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
	"ohmytai/backend/collector/simulate"
)

// stepped hands the frames over one at a time: the next one is sent only once
// the last has been recorded, as a second apart on a desktop.
type stepped struct {
	observe.Source
	recorded chan struct{}
}

type spy struct {
	observe.Sink
	recorded chan struct{}
}

func (s spy) SubmitWindow(g observe.Gate, sample observe.Sample, changed bool) bool {
	ok := s.Sink.(interface {
		SubmitWindow(observe.Gate, observe.Sample, bool) bool
	}).SubmitWindow(g, sample, changed)
	s.recorded <- struct{}{}
	return ok
}

func (s spy) EndObservations() { s.Sink.(interface{ EndObservations() }).EndObservations() }

func (s stepped) Run(ctx context.Context, sink observe.Sink) error {
	return s.Source.Run(ctx, spy{sink, s.recorded})
}

var desktopWindows = []simulate.Window{
	{Executable: "chrome.exe", PID: 4, Born: 40, HWND: 1},
	{Executable: "chrome.exe", PID: 4, Born: 40, HWND: 2},
	{Executable: "msedge.exe", PID: 5, Born: 50, HWND: 3},
	{Executable: "editor.exe", PID: 1, Born: 10, HWND: 4},
	{}, // nothing that is recorded
}

// The probe gives a query until shortly after its reading: readings of the
// past would not be asked about at all.
var later = time.Date(2035, 12, 1, 10, 0, 0, 0, time.UTC)

var appNames = map[string]string{"chrome.exe": "Chrome", "msedge.exe": "Edge", "editor.exe": "Editor"}

// use replays frames through the probe and returns the recorded day. With
// website nil the browsers are apps like any other.
func use(t *testing.T, frames []simulate.Frame, website collector.Website) activity.DaySnapshot {
	t.Helper()
	s := open(t, ":memory:", activity.Rules{Apps: map[string]activity.Rule{"Chrome": {}, "Edge": {}, "Editor": {Category: activity.Work}}})
	cfg := collector.Config{Website: website, Resolve: func(f collector.Foreground) (string, activity.Rule) {
		app := appNames[strings.ToLower(f.Executable)]
		rule := activity.Rule{}
		if app == "Editor" {
			rule.Category = activity.Work
		}
		return app, rule
	}}
	in, recorded := make(chan simulate.Frame), make(chan struct{}, len(frames))
	session, err := collector.StartSource(t.Context(), s, stepped{simulate.Source(s, cfg, in), recorded}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range frames {
		in <- f
		<-recorded
	}
	close(in)
	if err := session.Wait(); err != nil {
		t.Fatal(err)
	}
	return day(t, s, later)
}

// script is a stretch of use: windows change, input comes and goes, readings
// are early, late, doubled and missing.
func script(r *rand.Rand) []simulate.Frame {
	var out []simulate.Frame
	window, ms, input := desktopWindows[0], 0, uint64(100000)
	busy := true
	for range 80 + r.IntN(600) {
		switch r.IntN(12) {
		case 0:
			window = desktopWindows[r.IntN(len(desktopWindows))]
		case 1:
			window.Focus++
		case 2:
			busy = !busy
		}
		switch r.IntN(10) {
		case 0:
			ms += 1 + r.IntN(400) // a second reading in one second
		case 1:
			ms += 1400 + r.IntN(100)
		case 2:
			ms += 2500 // a gap
		default:
			ms += 990 + r.IntN(30)
		}
		tick := uint64(100000 + ms)
		if busy && r.IntN(3) != 0 {
			input = tick - uint64(r.IntN(200))
		}
		out = append(out, simulate.Frame{Window: window, Sample: observe.Sample{At: later.Add(time.Duration(ms) * time.Millisecond), Tick: tick, Input: uint32(input)}})
	}
	return out
}

// Sites split a browser's time and change nothing else: by apps, the day is
// the same to the second with them and without.
func TestSitesChangeNoAppTime(t *testing.T) {
	sites := []string{"", "example.com", "a.example.org", "learn.example", "not a name", "localhost"}
	var named, seen int64
	for run := range 150 {
		r := rand.New(rand.NewPCG(434, uint64(run)))
		frames := script(r)
		plain := use(t, frames, nil)
		changing := rand.New(rand.NewPCG(7, uint64(run)))
		front := "example.com"
		split := use(t, frames, func(_ context.Context, pid uint32, born uint64, _ bool) string {
			if pid != 4 && pid != 5 || born != uint64(pid)*10 {
				t.Errorf("asked about process %d born %d", pid, born)
			}
			if changing.IntN(3) == 0 {
				front = sites[changing.IntN(len(sites))]
			}
			return front
		})
		if !reflect.DeepEqual(plain.AppsRanking, split.AppsRanking) || !reflect.DeepEqual(plain.Details, split.Details) ||
			plain.Unified.TotalSeconds != split.Unified.TotalSeconds || plain.Unified.HourlySeconds != split.Unified.HourlySeconds ||
			!reflect.DeepEqual(plain.Unified.CategorySeconds, split.Unified.CategorySeconds) {
			t.Fatalf("run %d: %s", run, fmt.Sprint(plain.AppsRanking, plain.Details, "\n", split.AppsRanking, split.Details))
		}
		named += plain.Unified.TotalSeconds
		for _, v := range split.Unified.Timeline {
			switch {
			case v.Domain == "":
			case v.App == "Editor":
				t.Fatalf("run %d: a site of an app that is no browser: %+v", run, v)
			case v.Domain == "example.com" || v.Domain == "a.example.org" || v.Domain == "learn.example":
				seen += int64(v.End.Sub(v.Start) / time.Second)
			default:
				t.Fatalf("run %d: recorded %q", run, v.Domain)
			}
		}
	}
	// The check above is of something only if time was counted and split.
	if named < 5000 || seen < 1000 {
		t.Fatalf("too little to compare: %d seconds, %d with a site", named, seen)
	}
}

// A browser that is left out stays out, and no one is asked about it.
func TestExcludedBrowserIsNotAsked(t *testing.T) {
	s := open(t, ":memory:", activity.Rules{Apps: map[string]activity.Rule{"Chrome": {Policy: activity.Exclude}}})
	cfg := collector.Config{
		Resolve: func(collector.Foreground) (string, activity.Rule) {
			return "Chrome", activity.Rule{Policy: activity.Exclude}
		},
		Website: func(context.Context, uint32, uint64, bool) string {
			t.Error("asked about a browser that is not recorded")
			return "example.com"
		},
	}
	in, recorded := make(chan simulate.Frame), make(chan struct{}, 8)
	session, err := collector.StartSource(t.Context(), s, stepped{simulate.Source(s, cfg, in), recorded}, false)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		tick := uint64(100000 + i*1000)
		in <- simulate.Frame{Window: desktopWindows[0], Sample: observe.Sample{At: later.Add(time.Duration(i) * time.Second), Tick: tick, Input: uint32(tick)}}
		<-recorded
	}
	close(in)
	if err := session.Wait(); err != nil {
		t.Fatal(err)
	}
	if d := day(t, s, later); d.Unified.TotalSeconds != 0 || len(d.Unified.Timeline) != 0 {
		t.Fatal("counted", d.Unified.Timeline)
	}
}
