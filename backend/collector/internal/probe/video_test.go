package probe

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

type playing func(string) bool

func (p playing) Playing(executable string) bool { return p(executable) }

// idleFor is a frame of an application known only by identity, as the desktop
// host resolves it: no media source IDs, and no input for the given time.
func idleFor(id uint64, since time.Duration) native.Frame {
	const tick = 10_000_000
	return native.Frame{
		Sample: observe.Sample{At: time.Now(), App: "Player", Tick: tick, Input: uint32(tick - since.Milliseconds())},
		Target: native.Target{Key: native.Key{Revision: id}, Program: &native.Program{Executable: "vlc.exe", App: "Player"}},
	}
}

func TestPlayerIsAskedOnlyOnceInputIsQuiet(t *testing.T) {
	var asked atomic.Int32
	p := pipeline()
	p.Player = playing(func(executable string) bool {
		if executable != "vlc.exe" {
			t.Error(executable)
		}
		asked.Add(1)
		return true
	})
	p.Media = fake[bool](func(context.Context, native.Job) bool {
		t.Error("media sessions read without source IDs")
		return false
	})
	in, out, _ := launch(t, p)
	for i, since := range []time.Duration{0, time.Second, quietBeforeAsking - time.Millisecond} {
		in <- idleFor(uint64(i), since)
		if receive(t, out).Video {
			t.Fatal("video while input is recent", since)
		}
	}
	if asked.Load() != 0 {
		t.Fatal("asked while input is recent", asked.Load())
	}
	for i, since := range []time.Duration{quietBeforeAsking, time.Hour} {
		in <- idleFor(uint64(10+i), since)
		if !receive(t, out).Video {
			t.Fatal("not video", since)
		}
	}
	if asked.Load() != 2 {
		t.Fatal(asked.Load())
	}
}

func TestPlayerIsNotAskedWhenTheAnswerCannotCount(t *testing.T) {
	for name, change := range map[string]func(*Pipeline, *native.Frame, chan struct{}){
		"excluded": func(p *Pipeline, _ *native.Frame, _ chan struct{}) {
			p.Check = func(string, string) Decision { return Decision{Excluded: true} }
		},
		"input only": func(p *Pipeline, _ *native.Frame, _ chan struct{}) {
			p.Check = func(string, string) Decision { return Decision{InputOnly: true} }
		},
		"invalid rule": func(p *Pipeline, _ *native.Frame, _ chan struct{}) {
			p.Check = func(string, string) Decision { return Decision{Invalid: true} }
		},
		"paused": func(_ *Pipeline, f *native.Frame, _ chan struct{}) { f.Gate.Paused = true },
		"locked": func(_ *Pipeline, f *native.Frame, _ chan struct{}) { f.Sample.Locked = true },
		"asleep": func(_ *Pipeline, f *native.Frame, _ chan struct{}) { f.Sample.Sleeping = true },
		"no program": func(_ *Pipeline, f *native.Frame, _ chan struct{}) {
			f.Target.Program = nil
		},
		"private": func(_ *Pipeline, f *native.Frame, _ chan struct{}) { f.Sample.Mode = observe.Private },
	} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Int32
			p := pipeline()
			p.Player = playing(func(string) bool { asked.Add(1); return true })
			f := idleFor(1, time.Minute)
			change(&p, &f, nil)
			in, out, finish := launch(t, p)
			in <- f
			if receive(t, out).Video {
				t.Fatal("counted as video")
			}
			finish()
			if asked.Load() != 0 {
				t.Fatal("asked")
			}
		})
	}
}

func TestSlowPlayerNeverStallsOrAnswersLate(t *testing.T) {
	p := pipeline()
	release := make(chan struct{})
	var calls atomic.Int32
	p.Player = playing(func(string) bool {
		if calls.Add(1) == 1 {
			<-release // ignores the deadline, like a blocked system call
		}
		return false
	})
	in, out, finish := launch(t, p)
	began := time.Now()
	in <- idleFor(1, time.Minute)
	if s := receive(t, out); s.Video || s.App != "Player" {
		t.Fatal(s)
	}
	if waited := time.Since(began); waited > frameBudget+500*time.Millisecond {
		t.Fatal("frame held for", waited)
	}
	// Still blocked: later frames are delivered too, without video.
	in <- idleFor(2, time.Minute)
	if receive(t, out).Video {
		t.Fatal("video from a blocked player")
	}
	close(release)
	in <- idleFor(3, time.Minute)
	if receive(t, out).Video {
		t.Fatal("late answer applied")
	}
	finish()
}

func TestPlayerAnswerDoesNotFollowAWindowSwitch(t *testing.T) {
	p := pipeline()
	var current atomic.Bool
	current.Store(true)
	p.Current = func(native.Key) bool { return current.Load() }
	p.Player = playing(func(string) bool { current.Store(false); return true })
	in, out, _ := launch(t, p)
	in <- idleFor(1, time.Minute)
	if receive(t, out).Video {
		t.Fatal("video carried to another window")
	}
}

func TestMediaSourcesStillReadTheirSessions(t *testing.T) {
	p := pipeline()
	p.Player = playing(func(string) bool { t.Error("player asked for a program with media sources"); return false })
	in, out, _ := launch(t, p)
	in <- frame(1, make(chan struct{}))
	if !receive(t, out).Video {
		t.Fatal("sessions not read")
	}
}
