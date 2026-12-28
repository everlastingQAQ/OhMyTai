package tray

import (
	"testing"
	"time"
)

func TestClicks(t *testing.T) {
	t0 := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	var c clicks
	for i, s := range []struct {
		at       time.Duration
		event    uint32
		want     use
		keyboard bool
		down     time.Duration
	}{
		{0, evLButtonDown, useNothing, false, 0},
		{80, evSelect, usePanel, false, 0},
		// A double click: the panel on the first release, then the main
		// window, and nothing for the second release.
		{1000, evLButtonDown, useNothing, false, 0},
		{1080, evSelect, usePanel, false, 1000},
		{1200, evLButtonDbl, useMain, false, 0},
		{1280, evSelect, useNothing, false, 0},
		// The next click is one again.
		{3000, evLButtonDown, useNothing, false, 0},
		{3050, evSelect, usePanel, false, 3000},
		// Enter, told of twice.
		{5000, evKeySelect, usePanel, true, 5000},
		{5010, evKeySelect, useNothing, false, 0},
		{5500, evKeySelect, usePanel, true, 5500},
		// A release with no press heard of.
		{20000, evSelect, usePanel, false, 20000},
		{21000, 0x0202, useNothing, false, 0},
	} {
		got, click := c.on(s.event, t0.Add(s.at*time.Millisecond))
		if got != s.want || got == usePanel && (click.Keyboard != s.keyboard || !click.DownAt.Equal(t0.Add(s.down*time.Millisecond))) {
			t.Fatalf("step %d: %d %+v", i, got, click)
		}
	}
}
