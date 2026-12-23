package activity_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"ohmytai/backend/activity"
)

func TestAppendOnlyApprovalAndWinningUse(t *testing.T) {
	st, err := activity.Open(filepath.Join(t.TempDir(), "day.db"), activity.Rules{Apps: map[string]activity.Rule{"Excluded": {Policy: activity.Exclude}}})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	w, err := st.Writer()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Release()
	var seen []string
	note := func(name string) {
		if _, _, err := st.ForegroundPolicy(name, ""); err != nil {
			t.Error(err)
		}
		seen = append(seen, name)
	}
	for _, bad := range []string{"excluded", "Excluded", "untrusted/path", "bad@example"} {
		if err := st.RegisterApp(bad, activity.Rule{}, note); err != activity.ErrRules {
			t.Fatal(bad, err)
		}
	}
	for _, name := range []string{"Editor", "Editor", "Other", "Locked"} {
		if err := st.RegisterApp(name, activity.Rule{}, note); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.RegisterApp("Editor", activity.Rule{Policy: activity.Exclude}, nil); err != activity.ErrRules {
		t.Fatal(err)
	}
	if len(seen) != 0 {
		t.Fatal(seen)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 50 {
			if err := st.RegisterApp(fmt.Sprintf("App%d", i), activity.Rule{}, nil); err != nil {
				t.Error(err)
			}
		}
	})
	at := time.Unix(10000, 0)
	event := func(name string, state activity.State) activity.Event {
		return activity.Event{Start: at, End: at.Add(time.Second), App: name, State: state}
	}
	for _, other := range []activity.Event{event("Excluded", activity.Active), event("", activity.Locked), event("", activity.Paused)} {
		if _, err = w.Record(t.Context(), event("Locked", activity.Active), other); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 0 {
		t.Fatal("anonymous stops discovered an app", seen)
	}
	at = at.Add(time.Second)
	if _, err = w.Record(t.Context(), event("Editor", activity.Active), event("Other", activity.Idle)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen, []string{"Editor"}) {
		t.Fatal("lost first or promoted loser", seen)
	}
	if err = w.Reconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Second)
	if _, err = w.Record(t.Context(), event("Editor", activity.Active)); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Second)
	if _, err = w.Record(t.Context(), event("Other", activity.Active)); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if !slices.Equal(seen, []string{"Editor", "Other"}) {
		t.Fatal("duplicate or dropped discovery", seen)
	}
}
