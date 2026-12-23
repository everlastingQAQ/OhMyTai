package collector_test

import (
	"context"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
)

func TestSwitchAcrossScreensAndLateVideo(t *testing.T) {
	s := open(t, ":memory:", rules())
	session, err := collector.StartSource(t.Context(), s, source(func(ctx context.Context, sink observe.Sink) error {
		g := sink.Gate()
		for i := 0; i <= 10; i++ {
			// Screen A starts each second with a foreground, muted browser video.
			a := sample(start, i)
			a.App, a.Browser, a.Video, a.Mode, a.Domain = "Chrome", true, true, observe.Ordinary, "play.example"
			a.Input = 99000
			if i >= 4 {
				a.Input = 103200
			}
			if i >= 5 {
				a.Input = 104200
			}
			sink.Submit(g, a)
			if i == 3 || i == 4 {
				// A real input switches the foreground to the editor on screen B.
				b := sample(start, i)
				b.At = b.At.Add(200 * time.Millisecond)
				b.Tick += 200
				b.Input = uint32(b.Tick)
				sink.Submit(g, b)
				sink.Submit(g, a) // late first-screen response, no longer foreground
			}
		}
		return nil
	}), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Wait(); err != nil {
		t.Fatal(err)
	}
	d := day(t, s, start)
	if d.Unified.TotalSeconds != 10 || len(d.Unified.Ranking) != 2 || len(d.AppsRanking) != 2 ||
		d.Unified.Ranking[0].Name != "play.example" || d.Unified.Ranking[0].Seconds != 8 ||
		d.AppsRanking[0].Name != "Chrome" || d.AppsRanking[1].Name != "Editor" ||
		d.AppsRanking[1].Seconds != 2 || seconds(d, activity.ReasonVideo) != 8 {
		t.Fatal(d)
	}
}
