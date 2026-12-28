package collector_test

import (
	"context"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/internal/playback"
	"ohmytai/backend/collector/internal/probe"
	"ohmytai/backend/collector/observe"
)

// moment is what the desktop would see in one second.
type moment struct {
	executable, app       string // the focused application
	display               bool   // something asks for the display to stay on
	broken                bool   // the execution state cannot be read
	input, locked, asleep bool
}

// ahead keeps the pipeline's real query deadline in the future, so scripted
// hours can be replayed at once.
var ahead = time.Date(2090, 3, 4, 10, 0, 0, 0, time.UTC)

// desk replays a script through the probe pipeline, the player detector, the
// privacy filter, the timeline and the store.
func desk(t *testing.T, at time.Time, seconds int, script func(int) moment) *activity.Store {
	t.Helper()
	s := open(t, ":memory:", activity.Rules{Apps: map[string]activity.Rule{
		"Browser": {}, "Player": {}, "Editor": {}, "Music": {}, "Hidden": {Policy: activity.Exclude}, "AI": {Policy: activity.InputOnly},
	}})
	var run *collector.Session
	started := make(chan struct{})
	run, err := collector.StartSource(t.Context(), s, source(func(ctx context.Context, sink observe.Sink) error {
		<-started
		var now moment
		frames := make(chan native.Frame)
		delivered := make(chan bool)
		pipeline := probe.Pipeline{
			Player: playback.New(func() (uint32, bool) {
				if now.display {
					return 0x3, !now.broken
				}
				return 0x1, !now.broken
			}),
			Media:   noSessions{},
			Sites:   noSites{},
			Current: func(native.Key) bool { return true },
			Init:    func() func() { return func() {} },
			Check: func(app, domain string) probe.Decision {
				policy, restricted, err := s.ForegroundPolicy(app, domain)
				return probe.Decision{Invalid: err != nil, Excluded: policy == activity.Exclude, Restricted: restricted, InputOnly: policy == activity.InputOnly}
			},
		}
		done := make(chan struct{})
		go func() { defer close(done); pipeline.Run(ctx, frames, oneByOne{sink, delivered}) }()
		defer func() { close(frames); <-done }()
		lastInput := uint64(100000)
		var key native.Key
		var focused string
		for i := -1; i <= seconds; i++ {
			keepUp(run)
			// The pipeline is idle between frames, so the script may change.
			now = script(i)
			tick := uint64(100000 + (i+1)*1000)
			if now.input {
				lastInput = tick
			}
			if now.executable != focused {
				focused = now.executable
				key.Revision++
			}
			f := native.Frame{Gate: sink.Gate(), Sample: observe.Sample{
				At: at.Add(time.Duration(i) * time.Second), Tick: tick, Input: uint32(lastInput),
				Locked: now.locked, Sleeping: now.asleep,
			}}
			if !now.locked && !now.asleep {
				f.Sample.App = now.app
				f.Target = native.Target{Key: key, Program: &native.Program{Executable: now.executable, App: now.app}}
			}
			frames <- f
			if !<-delivered {
				return ctx.Err()
			}
		}
		return nil
	}), false)
	if err != nil {
		t.Fatal(err)
	}
	close(started)
	if err := run.Wait(); err != nil {
		t.Fatal(err)
	}
	return s
}

// noSites stands in for the address bar reader, which app-only programs never
// use either.
type noSites struct{}

func (noSites) Read(context.Context, native.Job) native.Site { return native.Site{} }
func (noSites) Reset()                                       {}

// noSessions stands in for the media session reader, which app-only programs
// never use.
type noSessions struct{}

func (noSessions) Read(context.Context, native.Job) bool { return false }
func (noSessions) Reset()                                {}

// oneByOne hands the next frame over only after this one was submitted, as the
// one-second sampling does.
type oneByOne struct {
	sink      observe.Sink
	delivered chan bool
}

func (o oneByOne) Gate() observe.Gate { return o.sink.Gate() }
func (o oneByOne) Submit(g observe.Gate, s observe.Sample) bool {
	ok := o.sink.Submit(g, s)
	o.delivered <- ok
	return ok
}

// times reports how a day was counted: the total, and of the seconds, those
// held as video and those deducted as idle.
func times(t *testing.T, s *activity.Store, at time.Time) (total, video, deducted int64) {
	t.Helper()
	d := day(t, s, at)
	return d.Unified.TotalSeconds, seconds(d, activity.ReasonVideo), seconds(d, activity.ReasonDeductedIdle)
}

func watching(exe, app string) moment { return moment{executable: exe, app: app, display: true} }

func working(exe, app string) moment { return moment{executable: exe, app: app, input: true} }

// 20 minutes of input, 30 of foreground video, 10 locked: 50 minutes.
func TestOwnersFiftyMinutes(t *testing.T) {
	for _, player := range [][2]string{{"chrome.exe", "Browser"}, {"msedge.exe", "Browser"}, {"firefox.exe", "Browser"}, {"vlc.exe", "Player"}, {"mpv.exe", "Player"}} {
		t.Run(player[0], func(t *testing.T) {
			s := desk(t, ahead, 3600, func(i int) moment {
				switch {
				case i < 1200:
					return working("code.exe", "Editor")
				case i < 3000:
					return watching(player[0], player[1])
				}
				return moment{locked: true}
			})
			total, video, idle := times(t, s, ahead)
			if total != 3000 || idle != 0 || video < 1770 || video > 1800 {
				t.Fatal(total, video, idle)
			}
		})
	}
}

func TestForegroundVideoEndsIdleAndSoDoesResuming(t *testing.T) {
	// Five minutes of use, ten of video, ten paused, ten of video again.
	s := desk(t, ahead, 2100, func(i int) moment {
		m := watching("vlc.exe", "Player")
		switch {
		case i < 300:
			m.input = true
		case i >= 900 && i < 1500:
			m.display = false // paused, or played to the end
		}
		return m
	})
	total, video, idle := times(t, s, ahead)
	// The pause is longer than five minutes, so all of it is idle. Counting
	// stops with the playback, not some time after it.
	if total != 1500 || idle != 600 || video < 1170 || video > 1200 {
		t.Fatal(total, video, idle)
	}
}

func TestShortPauseStaysCounted(t *testing.T) {
	s := desk(t, ahead, 1500, func(i int) moment {
		m := watching("mpv.exe", "Player")
		m.input = i < 60
		m.display = i < 600 || i >= 800
		return m
	})
	if total, _, idle := times(t, s, ahead); total != 1500 || idle != 0 {
		t.Fatal(total, idle)
	}
}

func TestNothingElseIsVideo(t *testing.T) {
	for name, after := range map[string]moment{
		// Audio alone never asks for the display.
		"music app":   {executable: "spotify.exe", app: "Music"},
		"music tab":   {executable: "chrome.exe", app: "Browser"},
		"ended video": {executable: "mpv.exe", app: "Player"},
		// A video on another screen while something else has focus.
		"second screen": {executable: "code.exe", app: "Editor", display: true},
		"focus switch":  {executable: "spotify.exe", app: "Music", display: true},
		// The signal is missing or failing: today's rule.
		"unreadable": {executable: "chrome.exe", app: "Browser", display: true, broken: true},
		// An application that counts input only.
		"input only": {executable: "chrome.exe", app: "AI", display: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := desk(t, ahead, 1200, func(i int) moment {
				if i < 300 {
					return working("code.exe", "Editor")
				}
				return after
			})
			// The five minutes of use and nothing after them.
			if total, video, _ := times(t, s, ahead); total != 300 || video != 0 {
				t.Fatal(total, video)
			}
		})
	}
}

func TestLockSleepAndExclusionStopVideo(t *testing.T) {
	for name, stop := range map[string]func(moment) moment{
		"locked":   func(m moment) moment { m.locked = true; return m },
		"asleep":   func(m moment) moment { m.asleep = true; return m },
		"excluded": func(m moment) moment { m.app = "Hidden"; m.executable = "vlc.exe"; return m },
	} {
		t.Run(name, func(t *testing.T) {
			s := desk(t, ahead, 1800, func(i int) moment {
				m := watching("chrome.exe", "Browser")
				m.input = i < 60
				if i >= 600 && i < 1200 {
					return stop(m)
				}
				return m
			})
			total, video, _ := times(t, s, ahead)
			if total != 1200 || video < 1080 || video > 1140 {
				t.Fatal(total, video)
			}
		})
	}
}

func TestVideoAcrossMidnight(t *testing.T) {
	at := time.Date(2090, 3, 4, 23, 40, 0, 0, time.UTC)
	s := desk(t, at, 2400, func(i int) moment {
		m := watching("firefox.exe", "Browser")
		m.input = i < 60
		return m
	})
	for _, v := range []time.Time{at, at.Add(20 * time.Minute)} {
		if total, _, idle := times(t, s, v); total != 1200 || idle != 0 {
			t.Fatal(v, total, idle)
		}
	}
}
