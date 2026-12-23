package supervisor

import (
	"testing"
	"time"

	"ohmytai/backend/collector"
)

func TestTerminalTotalsAndAlertClock(t *testing.T) {
	var totals writeTotals
	for range 3 {
		totals.add(collector.WriteState{CommittedSeconds: 2, SkippedSeconds: 1, LostConfirmed: 4, Unconfirmed: 5}, []collector.Fault{
			{Kind: "WriteLost", Seconds: 4}, {Kind: "WriteUnconfirmed", Seconds: 5}, {Kind: "Class", Class: "full"}, {Kind: "Source"},
		})
	}
	totals.add(collector.WriteState{CommittedSeconds: 6}, []collector.Fault{{Kind: "Class", Class: "busy"}})
	if totals.lastClass != "busy" || len(totals.faults) != 5 || totals.faults[0].Seconds != 12 || totals.faults[1].Seconds != 15 || totals.faults[3].Count != 3 {
		t.Fatal(totals)
	}
	now := time.Now()
	view := totals.view(collector.WriteState{State: "ok", CommittedSeconds: 1}, now)
	if view.OK || view.Lost != 12 || view.Unconfirmed != 15 || view.Committed != 13 || view.Skipped != 3 || view.Class != "" {
		t.Fatal(view)
	}
	for _, state := range []string{"retrying", "stalled", "delayed", "verifying", "full", "failed"} {
		w := collector.WriteState{State: state, PendingSeconds: 1, LastCommit: now}
		if totals.view(w, now.Add(30*time.Second-time.Nanosecond)).Delayed {
			t.Fatal("early alert")
		}
		if totals.view(w, now.Add(30*time.Second)).Delayed != in(state, "retrying", "stalled", "delayed") {
			t.Fatal(state)
		}
	}
}
