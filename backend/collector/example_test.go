package collector_test

import (
	"context"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
)

// The host calls this only after opt-in. This example is compiled but never
// executed by go test. Verify media identifiers on the target desktop.
func ExampleStart() {
	store, err := activity.Open(":memory:", activity.Rules{Apps: map[string]activity.Rule{
		"Editor": {Category: activity.Work},
		"Chrome": {},
	}})
	if err != nil {
		return
	}
	defer store.Close()

	session, err := collector.Start(context.Background(), store, collector.Config{
		Programs: []collector.Program{
			{Executable: "notepad.exe", App: "Editor"},
			{Executable: "chrome.exe", App: "Chrome", Browser: true, MediaIDs: []string{"Chrome", "chrome.exe"}},
		},
		Paused: true, // the host restores the saved preference here
	})
	if err != nil {
		return
	}

	// Call these from host actions. Keep the session alive when hiding a view.
	session.Resume()
	session.Pause()
	if err := session.Stop(); err != nil {
		// Surface the failure to the user before closing the store.
		return
	}
}
