// Package flyout holds the rules of the tray panel that need no window: what a
// click at the icon means, and where on the screen the panel goes.
package flyout

// Rect is in physical screen pixels; R and B are outside it.
type Rect struct {
	L int `json:"l"`
	T int `json:"t"`
	R int `json:"r"`
	B int `json:"b"`
}

// Empty reports a rect that holds nothing.
func (r Rect) Empty() bool { return r.R <= r.L || r.B <= r.T }

func (r Rect) overlaps(o Rect) bool { return r.L < o.R && o.L < r.R && r.T < o.B && o.T < r.B }

// Ask is a click on its way to the window process, numbered so that a window
// that is about to leave can say what it has seen.
type Ask struct {
	Ask   uint64 `json:"ask"`
	Click Click  `json:"click"`
}

// Edge is the side of the screen a taskbar sits on.
type Edge int

const (
	EdgeUnknown Edge = iota
	Left
	Top
	Right
	Bottom
)

// Click is one use of the tray icon.
type Click struct {
	Icon     Rect  `json:"icon"` // the icon, or where the system says it was used
	Bar      Rect  `json:"bar"`  // the taskbar, if the system tells
	Keyboard bool  `json:"keyboard"`
	DownAt   int64 `json:"downAt"` // Unix ms at which the button or key went down
}
