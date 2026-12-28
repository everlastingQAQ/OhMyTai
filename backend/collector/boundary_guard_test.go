package collector_test

import (
	"context"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/internal/probe"
	"ohmytai/backend/collector/observe"
)

func reasonAt(t *testing.T, d activity.DaySnapshot, at time.Time) activity.Reason {
	t.Helper()
	for _, v := range d.Details {
		if !at.Before(v.Start) && at.Before(v.End) {
			return v.Reason
		}
	}
	t.Fatal("missing detail")
	return activity.ReasonUnobserved
}

func TestUncertainIntervalStaysUnobserved(t *testing.T) {
	for _, name := range []string{
		"other app", "unknown mode", "video starts", "video ends", "input within interval",
		"lost", "invalid", "lock", "sleep", "private", "excluded", "pause", "quick pause", "backstep",
		"clock skew", "long interval", "future input", "wrap", "no foreground",
	} {
		t.Run(name, func(t *testing.T) {
			cfg := rules()
			cfg.Domains = map[string]activity.Rule{"hidden.example": {Policy: activity.Exclude}}
			s := open(t, ":memory:", cfg)
			drive(t, s, func(h *collector.Session, k observe.Sink) {
				a := atMillis(start, 999)
				a.App, a.Browser, a.Mode, a.Domain, a.Video = "Chrome", true, observe.Ordinary, "learn.example", true
				b := within(a, 1001)
				switch name {
				case "other app":
					b = atMillis(start, 2000)
					b.Video = true
				case "unknown mode":
					b.Mode, b.Domain = observe.Unverified, ""
				case "video starts":
					a.Video = false
				case "video ends":
					b.Video = false
				case "input within interval":
					b.Input = 101500
				case "lost":
					b.Lost = true
				case "invalid":
					b.Invalid = true
				case "lock":
					b.Locked = true
				case "sleep":
					b.Sleeping = true
				case "private":
					b.Mode = observe.Private
				case "excluded":
					b.Domain = "sub.hidden.example"
				case "clock skew":
					b.Tick += 251
				case "long interval":
					b = within(a, 1501)
				case "future input":
					b.Input = uint32(b.Tick + 1)
				case "wrap":
					a.Tick = 1<<32 - 500
					b.Tick = a.Tick + 1001
					a.Input, b.Input = 0, 0
				case "no foreground":
					b.App = ""
				}
				submit(k, a)
				switch name {
				case "pause":
					h.Pause()
				case "quick pause":
					h.Pause()
					h.Resume()
				case "backstep":
					back := within(a, 1)
					back.At = a.At.Add(-time.Second)
					submit(k, back)
				}
				submit(k, b)
				h.Resume()
				submit(k, within(b, 1000))
			})
			d := day(t, s, start)
			if reasonAt(t, d, start.Add(time.Second)) != activity.ReasonUnobserved {
				t.Fatal("attribution over uncertain interval", d.Details)
			}
		})
	}
}

// A change of site within one app does not make the second between the two
// readings uncertain: it is the app's, and no site's. So an app's time is the
// same whether or not its sites are known.
func TestChangeOfSiteKeepsTheApp(t *testing.T) {
	s := open(t, ":memory:", rules())
	drive(t, s, func(h *collector.Session, k observe.Sink) {
		a := atMillis(start, 999)
		a.App, a.Browser, a.Mode, a.Domain, a.Video = "Chrome", true, observe.Ordinary, "learn.example", true
		b := within(a, 1001)
		b.Domain = "other.example"
		submit(k, a)
		submit(k, b)
		submit(k, within(b, 1000))
	})
	d := day(t, s, start)
	between := start.Add(time.Second)
	for _, v := range d.Unified.Timeline {
		if !between.Before(v.Start) && between.Before(v.End) {
			if v.App != "Chrome" || v.Domain != "" {
				t.Fatalf("the second between two sites: %+v", v)
			}
			return
		}
	}
	t.Fatal("the second between two sites was lost", d.Details)
}

func TestNativeSwitchWithinOneApp(t *testing.T) {
	for _, name := range []string{"steady", "different window", "changed revision", "stale left", "stale right"} {
		t.Run(name, func(t *testing.T) {
			s := open(t, ":memory:", rules())
			h, err := collector.StartSource(t.Context(), s, source(func(ctx context.Context, k observe.Sink) error {
				frames := make(chan native.Frame, 4)
				key := native.Key{HWND: 1, Revision: 1}
				for _, ms := range []int{-1, 999, 2000, 3000} {
					p := atMillis(start, ms)
					p.Input = 100999
					if ms < 0 {
						p.Input = uint32(p.Tick)
					}
					if ms == 2000 {
						switch name {
						case "different window":
							key.HWND++
						case "changed revision":
							key.Revision++
						}
					}
					frames <- native.Frame{Gate: k.Gate(), Sample: p, Target: native.Target{Key: key, Program: &native.Program{App: p.App}}}
				}
				close(frames)
				n := 0
				p := probe.Pipeline{
					Init:  func() func() { return func() {} },
					Sites: reader[native.Site](func(context.Context, native.Job) native.Site { return native.Site{} }),
					Media: reader[bool](func(context.Context, native.Job) bool { return false }),
					Check: func(string, string) probe.Decision { return probe.Decision{} },
					Current: func(native.Key) bool {
						n++
						return !(name == "stale left" && n == 2 || name == "stale right" && n == 3)
					},
				}
				p.Run(ctx, frames, k)
				return nil
			}), false)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.Wait(); err != nil {
				t.Fatal(err)
			}
			d := day(t, s, start)
			want := activity.ReasonUnobserved
			if name == "steady" {
				want = activity.ReasonShortIdle
			}
			if reasonAt(t, d, start.Add(time.Second)) != want ||
				reasonAt(t, d, start) != activity.ReasonActive ||
				reasonAt(t, d, start.Add(2*time.Second)) != activity.ReasonShortIdle {
				t.Fatal(d.Details)
			}
		})
	}
}
