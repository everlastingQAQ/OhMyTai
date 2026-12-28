package flyout

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) Click { return Click{DownAt: t0.Add(d).UnixMilli()} }

func TestClicks(t *testing.T) {
	var p Panel
	step := func(got, want Action) {
		t.Helper()
		if got != want {
			t.Fatalf("action %d, want %d", got, want)
		}
	}
	step(p.Click(at(0)), Load)
	step(p.Drawn(), Show)
	step(p.Drawn(), Show) // another height: placed anew
	step(p.Click(at(time.Second)), Hide)
	// Warm: at once, and no second drawing needed.
	step(p.Click(at(2*time.Second)), Show)
	// The click at the icon blurs first; it must not open it again.
	step(p.Blur(t0.Add(3*time.Second+20*time.Millisecond)), Hide)
	step(p.Click(at(3*time.Second)), Nothing)
	// The one after that opens.
	step(p.Click(at(4*time.Second)), Show)
	// Closed by a click elsewhere, then the icon much later.
	step(p.Blur(t0.Add(5*time.Second)), Hide)
	step(p.Click(at(9*time.Second)), Show)
	// Esc and the main window leave no such trace.
	step(p.Close(), Hide)
	step(p.Close(), Nothing)
	step(p.Click(at(9*time.Second)), Show)
	step(p.Close(), Hide)
	step(p.Blur(t0.Add(10*time.Second)), Nothing)

	p.Gone()
	step(p.Click(at(20*time.Second)), Load)
	// A second click before it is drawn calls it off.
	step(p.Click(at(21*time.Second)), Hide)
	step(p.Drawn(), Nothing)
	if !p.Closed() {
		t.Fatal("open")
	}
}

func TestPlace(t *testing.T) {
	full := Rect{0, 0, 1920, 1080}
	for name, c := range map[string]struct {
		click Click
		s     Screen
		w, h  int
		x, y  int
	}{
		"bottom": {Click{Icon: Rect{1700, 1044, 1724, 1068}}, Screen{full, Rect{0, 0, 1920, 1032}}, 300, 400, 1562, 620},
		// At the corner it stays a gap off the right end.
		"bottom corner": {Click{Icon: Rect{1890, 1044, 1914, 1068}}, Screen{full, Rect{0, 0, 1920, 1032}}, 300, 400, 1608, 620},
		"top":           {Click{Icon: Rect{1700, 12, 1724, 36}}, Screen{full, Rect{0, 48, 1920, 1080}}, 300, 400, 1562, 60},
		"left":          {Click{Icon: Rect{12, 900, 36, 924}}, Screen{full, Rect{62, 0, 1920, 1080}}, 300, 400, 74, 668},
		"right":         {Click{Icon: Rect{1884, 900, 1908, 924}}, Screen{full, Rect{0, 0, 1858, 1080}}, 300, 400, 1546, 668},
		// Among the hidden icons: above the taskbar, level with the icon.
		"overflow": {Click{Icon: Rect{1600, 900, 1624, 924}}, Screen{full, Rect{0, 0, 1920, 1032}}, 300, 400, 1462, 620},
		"hidden bar": {Click{Icon: Rect{1700, 1044, 1724, 1068}, Bar: Rect{0, 1032, 1920, 1080}},
			Screen{full, full}, 300, 400, 1562, 620},
		"hidden bar on the left": {Click{Icon: Rect{12, 900, 36, 924}, Bar: Rect{0, 0, 62, 1080}},
			Screen{full, full}, 300, 400, 74, 668},
		"hidden bar, nothing told":        {Click{Icon: Rect{1700, 1044, 1724, 1068}}, Screen{full, full}, 300, 400, 1562, 632},
		"hidden bar on top, nothing told": {Click{Icon: Rect{900, 10, 924, 34}}, Screen{full, full}, 300, 400, 762, 46},
		// A second screen left of and above the first, at 150 %; the taskbar
		// told of is the first screen's.
		"second screen": {Click{Icon: Rect{-200, -66, -164, -30}, Bar: Rect{0, 1032, 1920, 1080}},
			Screen{Rect{-2560, -1440, 0, 0}, Rect{-2560, -1440, 0, -72}}, 450, 600, -462, -684},
		"200 %": {Click{Icon: Rect{3500, 2090, 3548, 2138}}, Screen{Rect{0, 0, 3840, 2160}, Rect{0, 0, 3840, 2064}}, 600, 800, 3224, 1252},
		// Too small for the gaps, then too small for the panel.
		"low screen":   {Click{Icon: Rect{700, 370, 724, 394}}, Screen{Rect{0, 0, 800, 400}, Rect{0, 0, 800, 360}}, 300, 350, 488, 0},
		"tiny screen":  {Click{Icon: Rect{100, 180, 124, 200}}, Screen{Rect{0, 0, 200, 200}, Rect{0, 0, 200, 170}}, 300, 400, 0, 0},
		"no work area": {Click{Icon: Rect{1700, 1044, 1724, 1068}}, Screen{All: full}, 300, 400, 1562, 668},
	} {
		x, y := Place(c.click, c.s, c.w, c.h, 12)
		if x != c.x || y != c.y {
			t.Errorf("%s: %d,%d want %d,%d", name, x, y, c.x, c.y)
		}
		if c.w <= c.s.All.R-c.s.All.L && c.h <= c.s.All.B-c.s.All.T &&
			(x < c.s.All.L || y < c.s.All.T || x+c.w > c.s.All.R || y+c.h > c.s.All.B) {
			t.Errorf("%s: off the screen at %d,%d", name, x, y)
		}
	}
}
