//go:build devbridge

// Seeded history: records under plain names that have no row in the settings,
// as an import from an earlier tool leaves them. Test data only.
package main

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	"ohmytai/backend/activity"
)

// historyRecord is one stretch of use: an app, the word it was stored with, when
// it began, counted back from now, and how long it took.
// FromHour counts Ago back from the start of the running hour instead: the record
// then stands at the same time of day whenever the background is started.
type historyRecord struct {
	App      string            `json:"app"`
	Category activity.Category `json:"category"`
	Ago      int64             `json:"ago"`
	FromHour bool              `json:"fromHour"`
	Seconds  int64             `json:"seconds"`
}

// seedHistory writes the records of the file into the database before the
// background opens it. The records must not overlap.
func seedHistory(database, file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var records []historyRecord
	if err := json.Unmarshal(b, &records); err != nil {
		return err
	}
	now := time.Now().Truncate(time.Second)
	// One store takes one spelling of a name; an import may have left several.
	for len(records) > 0 {
		spelled := map[string]string{}
		var taken, left []historyRecord
		for _, r := range records {
			key := strings.ToLower(r.App)
			if was, ok := spelled[key]; ok && was != r.App {
				left = append(left, r)
				continue
			}
			spelled[key] = r.App
			taken = append(taken, r)
		}
		if err := record(database, now, taken); err != nil {
			return err
		}
		records = left
	}
	return nil
}

func record(database string, now time.Time, records []historyRecord) error {
	rules := activity.Rules{Apps: map[string]activity.Rule{}}
	events := make([]activity.Event, 0, len(records))
	for _, r := range records {
		rules.Apps[r.App] = activity.Rule{Category: r.Category}
		from := now
		if r.FromHour {
			from = now.Truncate(time.Hour)
		}
		start := from.Add(-time.Duration(r.Ago) * time.Second)
		events = append(events, activity.Event{Start: start, End: start.Add(time.Duration(r.Seconds) * time.Second), App: r.App, State: activity.Active})
	}
	store, err := activity.Open(database, rules)
	if err != nil {
		return err
	}
	for part := range slices.Chunk(events, 200) {
		if err := store.Record(context.Background(), part...); err != nil {
			store.Close()
			return err
		}
	}
	return store.Close()
}
