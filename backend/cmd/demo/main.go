// Command demo runs with synthetic observations and an in-memory database.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"ohmytai/backend/activity"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	store, err := activity.Open(":memory:", activity.Rules{
		Apps: map[string]activity.Rule{"Browser": {}},
		Domains: map[string]activity.Rule{
			"learn.example": {Category: activity.Study},
			"video.example": {Category: activity.Entertainment},
		},
	})
	if err != nil {
		return err
	}
	defer store.Close()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	err = store.Record(ctx,
		activity.Event{Start: at(0), End: at(40), App: "Browser", Domain: "learn.example", State: activity.Active},
		activity.Event{Start: at(40), End: at(55), App: "Browser", Domain: "video.example", State: activity.ForegroundVideo, Muted: true},
		activity.Event{Start: at(55), End: at(60), App: "Browser", State: activity.Active},
		activity.Event{Start: at(60), End: at(70), State: activity.Locked},
	)
	if err != nil {
		return err
	}
	day, err := store.ReadDay(ctx, start)
	if err != nil {
		return err
	}
	for _, view := range []struct {
		label string
		rows  []activity.Usage
	}{
		{"unified", day.Unified.Ranking},
		{"apps", day.AppsRanking},
	} {
		fmt.Printf("%s %s (%d min)\n", day.Unified.Date, view.label, day.Unified.TotalSeconds/60)
		for _, row := range view.rows {
			fmt.Printf("  %s %s %d min\n", row.Kind, row.Name, row.Seconds/60)
		}
	}
	return nil
}
