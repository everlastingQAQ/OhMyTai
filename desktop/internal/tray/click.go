package tray

import "time"

// What Explorer says about the icon, turned into what was meant. A click opens
// the panel at once; the second one of a double click opens the main window.

// Rect is in physical screen pixels.
type Rect struct{ L, T, R, B int32 }

// Click is one use of the icon that asks for the panel.
type Click struct {
	Icon, Bar Rect // the icon, and the taskbar if the system tells
	Keyboard  bool
	DownAt    time.Time // when the button or key went down
}

type use int

const (
	useNothing use = iota
	usePanel
	useMain
)

// The messages of the icon that matter to a click.
const (
	evLButtonDown = 0x0201
	evLButtonDbl  = 0x0203
	evSelect      = 0x0400 // NIN_SELECT
	evKeySelect   = 0x0401 // NIN_KEYSELECT
)

// keyRepeat covers Enter being told of twice.
const keyRepeat = 300 * time.Millisecond

type clicks struct {
	down, key time.Time
	double    bool // the next release belongs to a double click
}

// on returns what the message asks for, and for a panel how it was asked.
func (c *clicks) on(event uint32, now time.Time) (use, Click) {
	switch event {
	case evLButtonDown:
		c.down, c.double = now, false
	case evLButtonDbl:
		c.double = true
		return useMain, Click{}
	case evSelect:
		if c.double {
			c.double = false
			return useNothing, Click{}
		}
		down := c.down
		c.down = time.Time{}
		if down.IsZero() || now.Sub(down) > 5*time.Second {
			down = now
		}
		return usePanel, Click{DownAt: down}
	case evKeySelect:
		if !c.key.IsZero() && now.Sub(c.key) < keyRepeat {
			return useNothing, Click{}
		}
		c.key = now
		return usePanel, Click{DownAt: now, Keyboard: true}
	}
	return useNothing, Click{}
}
