package collector_test

import (
	"reflect"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
)

func within(p observe.Sample, ms int) observe.Sample {
	p.Tick += uint64(ms)
	p.At = p.At.Add(time.Duration(ms) * time.Millisecond)
	return p
}

func TestStopEvidenceSurvivesLossAndRollback(t *testing.T) {
	for _, tc := range []struct {
		name string
		want activity.Reason
	}{
		{"private", activity.ReasonUnknown}, {"excluded", activity.ReasonExcluded},
		{"lock", activity.ReasonLocked}, {"sleep", activity.ReasonSleeping},
		{"pause", activity.ReasonPaused}, {"quick", activity.ReasonPaused},
		{"rollback", activity.ReasonLocked}, {"previous second", activity.ReasonLocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := rules()
			cfg.Domains = map[string]activity.Rule{"hidden.example": {Policy: activity.Exclude}}
			s := open(t, ":memory:", cfg)
			drive(t, s, func(h *collector.Session, k observe.Sink) {
				p := within(sample(start, 0), 500)
				p.App, p.Browser, p.Mode, p.Video = "Chrome", true, observe.Ordinary, true
				p.Domain = "public.example"
				switch tc.name {
				case "private":
					p.Mode = observe.Private
				case "excluded":
					p.Domain = "child.hidden.example"
				case "sleep":
					p.Sleeping = true
				case "pause":
					h.Pause()
				case "quick":
				default:
					p.Locked = true
				}
				submit(k, p)
				if tc.name == "quick" {
					old := k.Gate()
					h.Pause()
					h.Resume()
					k.Submit(old, within(sample(start, 0), 950))
				}
				h.Resume()
				p = within(sample(start, 0), 700)
				p.Video = true
				switch tc.name {
				case "rollback":
					p.At = p.At.Add(-300 * time.Millisecond)
				case "previous second":
					back := p
					back.At = start.Add(-time.Second)
					submit(k, back)
					p.Tick++
				case "quick":
				default:
					p.Lost = true
				}
				submit(k, p)
				for i := 1; i <= 2; i++ {
					next := sample(start, i)
					next.Video = true
					next.Input = 100000
					submit(k, next)
				}
			})
			d := day(t, s, start)
			if seconds(d, tc.want) != 1 || d.Unified.TotalSeconds != 1 || len(d.Unified.Timeline) != 1 ||
				!d.Unified.Timeline[0].Start.Equal(start.Add(time.Second)) || d.Unified.Timeline[0].App != "Editor" {
				t.Fatal(d.Details, d.Unified.Timeline)
			}
		})
	}
}

func TestPartialSecondAfterResumeOrInitialLoss(t *testing.T) {
	for _, name := range []string{"resume", "initial loss"} {
		t.Run(name, func(t *testing.T) {
			s := open(t, ":memory:", rules())
			drive(t, s, func(h *collector.Session, k observe.Sink) {
				if name == "resume" {
					h.Pause()
					submit(k, sample(start, 0))
					h.Resume()
				}
				p := within(sample(start, 1), 300)
				p.Video, p.Lost = true, name == "initial loss"
				submit(k, p)
				for i := 2; i <= 3; i++ {
					next := sample(start, i)
					next.Video, next.Input = true, p.Input
					submit(k, next)
				}
			})
			got := day(t, s, start)
			if got.Unified.TotalSeconds != 1 || seconds(got, activity.ReasonVideo) != 1 ||
				!got.Unified.Timeline[0].Start.Equal(start.Add(2*time.Second)) {
				t.Fatal(got.Details)
			}
		})
	}
}

func TestSameSecondMatchesRecordRegardlessOfOrder(t *testing.T) {
	type vote struct {
		app, domain string
		state       activity.State
	}
	a := vote{"Editor", "", activity.Active}
	b := vote{"Chrome", "", activity.Active}
	video := vote{"Chrome", "", activity.ForegroundVideo}
	idle := vote{"Chrome", "", activity.Idle}
	site := vote{"Chrome", "www.learn.example", activity.Active}
	at := start.Truncate(24 * time.Hour).Add(24*time.Hour - time.Second)
	for _, tc := range [][2]vote{{a, idle}, {a, video}, {video, idle}, {a, b}, {site, b}, {site, {"Chrome", "a.example", activity.Active}}} {
		for _, reverse := range []bool{false, true} {
			if reverse {
				tc[0], tc[1] = tc[1], tc[0]
			}
			s, oracle := open(t, ":memory:", rules()), open(t, ":memory:", rules())
			var events []activity.Event
			for _, v := range tc {
				events = append(events, activity.Event{Start: at, End: at.Add(time.Second), App: v.app, Domain: v.domain, State: v.state})
			}
			if err := oracle.Record(t.Context(), events...); err != nil {
				t.Fatal(err)
			}
			drive(t, s, func(_ *collector.Session, k observe.Sink) {
				// A preceding video keeps an idle-first sample legitimate.
				prev := sample(at, -1)
				prev.Video = true
				submit(k, prev)
				input := prev.Input
				for i, v := range tc {
					p := within(sample(at, 0), 400*i)
					if v.state == activity.Active {
						input = uint32(p.Tick)
					}
					p.App, p.Browser, p.Video, p.Input = v.app, v.app == "Chrome", v.state == activity.ForegroundVideo, input
					if v.domain != "" {
						p.Mode, p.Domain = observe.Ordinary, v.domain
					}
					submit(k, p)
				}
				submit(k, sample(at, 1), sample(at, 2))
			})
			if err := oracle.Record(t.Context(), activity.Event{Start: at.Add(-time.Second), End: at, App: "Editor", State: activity.ForegroundVideo}); err != nil {
				t.Fatal(err)
			}
			got, want := day(t, s, at), day(t, oracle, at)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("votes %v got %v want %v", tc, got.Details, want.Details)
			}
			if next := day(t, s, at.Add(time.Second)); next.Unified.TotalSeconds != 1 {
				t.Fatal("midnight group was split")
			}
		}
	}
}

func TestInputBeforeIdleKeeps299(t *testing.T) {
	s := open(t, ":memory:", rules())
	drive(t, s, func(_ *collector.Session, k observe.Sink) {
		submit(k, sample(start, -1), sample(start, 0))
		for i := 0; i <= 300; i++ {
			p := sample(start, i)
			p.App, p.Browser, p.Input = "Chrome", true, 100000
			if i == 0 {
				p = within(p, 400)
			}
			submit(k, p)
		}
	})
	d := day(t, s, start)
	if d.Unified.TotalSeconds != 300 || seconds(d, activity.ReasonActive) != 1 || seconds(d, activity.ReasonShortIdle) != 299 {
		t.Fatal(d.Details)
	}
}
