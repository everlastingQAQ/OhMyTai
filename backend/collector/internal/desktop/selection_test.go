package desktop

import (
	"testing"
	"time"
)

func TestSelectionsAreBounded(t *testing.T) {
	start := time.Now()
	var s selections
	if act, wait := s.due(start); act || wait != 0 {
		t.Fatal("nothing was raised")
	}
	// By hand, one now and then: each counts at once.
	for _, at := range []time.Duration{0, 3 * time.Second, 10 * time.Second} {
		s.raise()
		if act, _ := s.due(start.Add(at)); !act {
			t.Fatal("held back", at)
		}
	}
	// One every 10 ms for 20 s: one a second, and the last is not lost.
	var acted []time.Time
	from := start.Add(time.Minute)
	now := from
	for ; now.Before(from.Add(20 * time.Second)); now = now.Add(10 * time.Millisecond) {
		s.raise()
		if act, wait := s.due(now); act {
			acted = append(acted, now)
		} else if wait <= 0 || wait > selectionGap {
			t.Fatal("wait", wait)
		}
	}
	for i := 1; i < len(acted); i++ {
		if acted[i].Sub(acted[i-1]) < selectionGap {
			t.Fatal("too close", acted[i].Sub(acted[i-1]))
		}
	}
	if len(acted) != 20 {
		t.Fatal(len(acted))
	}
	act, wait := s.due(now)
	if !act {
		act, _ = s.due(now.Add(wait))
	}
	if !act {
		t.Fatal("the last one was dropped")
	}
	if act, wait := s.due(now.Add(time.Hour)); act || wait != 0 {
		t.Fatal("acted on twice")
	}
}

func TestAWaitingSelectionIsForgottenWithItsWindow(t *testing.T) {
	start := time.Now()
	var s selections
	s.raise()
	s.due(start)
	s.raise() // within the gap: waits
	s.forget()
	if act, wait := s.due(start.Add(2 * selectionGap)); act || wait != 0 {
		t.Fatal("acted on against another window")
	}
	// The next one is of the new window and counts, held no longer than the gap.
	s.raise()
	if act, _ := s.due(start.Add(3 * selectionGap)); !act {
		t.Fatal("held back")
	}
}
