package ui

import (
	"encoding/json"
	"sync"
	"time"

	"ohmytai/desktop/internal/flyout"
)

// The desk decides which windows the process has: the main window, the tray
// panel, both or, for a moment, neither. It knows no window itself, only what
// it may ask of the stage.

const (
	// linger is how long a closed panel is kept, so that a second look is
	// there at once.
	linger = 15 * time.Second
	// loadWait bounds the wait for the panel's first drawing.
	loadWait = 10 * time.Second
)

// stage is what the desk can do on the screen. None of it may block, nor call
// the desk back before it has returned.
type stage interface {
	Main() // the main window, made or brought forward
	Load() // the panel, made off the screen
	// Show puts the panel on the screen, placed by the click and as high as
	// its page is. fresh: it was not there before.
	Show(c flyout.Click, height int, fresh bool)
	Hide()
	Drop()             // the panel, ended
	Leave(seen uint64) // tell the background what was seen, and end
	Fail()             // end: the panel did not come up and there is nothing else
	After(d time.Duration, f func()) (cancel func())
}

// inbox takes the background's requests from the moment the link is up; the
// desk comes later, and gets them in the order they came.
type inbox struct {
	mu      sync.Mutex
	desk    *desk
	waiting []request
}

type request struct {
	name    string
	payload json.RawMessage
}

// take keeps or passes on an event of the link; others are not for the desk.
func (i *inbox) take(name string, payload json.RawMessage) {
	if name != "ui.focus" && name != "ui.panel" {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.desk == nil {
		i.waiting = append(i.waiting, request{name, payload})
		return
	}
	i.desk.event(name, payload)
}

// open hands the desk what has waited, and all that follows.
func (i *inbox) open(d *desk) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for _, r := range i.waiting {
		d.event(r.name, r.payload)
	}
	i.desk, i.waiting = d, nil
}

func (d *desk) event(name string, payload json.RawMessage) {
	switch name {
	case "ui.focus":
		var q struct {
			Ask uint64 `json:"ask"`
		}
		// A request that cannot be read is still one for the window.
		_ = json.Unmarshal(payload, &q)
		d.focus(q.Ask)
	case "ui.panel":
		var a flyout.Ask
		if json.Unmarshal(payload, &a) == nil {
			d.ask(a)
		}
	}
}

type desk struct {
	mu    sync.Mutex
	stage stage
	panel flyout.Panel
	main  bool // there is a main window
	made  bool // there is a panel window
	ended bool
	click flyout.Click
	// height is the page's, as it last said.
	height int
	// seen is the latest request heard of.
	seen uint64

	stopLinger, stopLoad func()
}

func newDesk(s stage) *desk { return &desk{stage: s} }

// start is called once, with what the process was started for. For the panel
// alone, the request for it is still on its way.
func (d *desk) start(panelOnly bool) {
	d.do(func() {
		if panelOnly {
			d.await()
			return
		}
		d.openMain()
	})
}

// focus is the main window asked for.
func (d *desk) focus(ask uint64) {
	d.do(func() {
		d.seen = max(d.seen, ask)
		d.close()
		d.openMain()
	})
}

// ask is a click at the tray icon.
func (d *desk) ask(a flyout.Ask) {
	d.do(func() {
		d.seen = max(d.seen, a.Ask)
		d.click = a.Click
		switch d.panel.Click(a.Click) {
		case flyout.Load:
			d.stayLonger()
			if !d.made {
				d.made = true
				d.stage.Load()
			}
			d.await()
		case flyout.Show:
			d.stayLonger()
			d.stage.Show(d.click, d.height, true)
		case flyout.Hide:
			d.hidden()
		case flyout.Nothing:
		}
	})
}

// drawn is the panel's page having drawn itself, at first or at another height.
func (d *desk) drawn(height int) {
	d.do(func() {
		if !d.made || height <= 0 {
			return
		}
		d.height = height
		d.stopAwait()
		was := d.panel.Open()
		if d.panel.Drawn() == flyout.Show {
			d.stayLonger()
			d.stage.Show(d.click, height, !was)
		} else if d.stopLinger == nil {
			d.hidden() // closed again while it was loading
		}
	})
}

// blur is the panel having lost the focus.
func (d *desk) blur(now time.Time) {
	d.do(func() {
		if d.panel.Blur(now) == flyout.Hide {
			d.hidden()
		}
	})
}

// escape is the panel told to close.
func (d *desk) escape() { d.do(d.close) }

// toMain is the panel's way to the main window.
func (d *desk) toMain() {
	d.do(func() {
		d.close()
		d.openMain()
	})
}

// mainClosed is the main window gone.
func (d *desk) mainClosed() {
	d.do(func() {
		d.main = false
		if d.panel.Closed() {
			d.leave()
		}
	})
}

// panelClosed is the panel window gone without the desk having asked.
func (d *desk) panelClosed() {
	d.do(func() {
		d.forget()
		if !d.main {
			d.leave()
		}
	})
}

func (d *desk) do(f func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.ended {
		f()
	}
}

func (d *desk) openMain() {
	d.main = true
	d.stage.Main()
}

func (d *desk) close() {
	if d.panel.Close() == flyout.Hide {
		d.hidden()
	}
}

// hidden takes the panel off the screen and starts the time it is kept. A
// panel closed before its first drawing is no longer waited for: nothing is
// owed to that click.
func (d *desk) hidden() {
	d.stopAwait()
	d.stage.Hide()
	d.stayLonger()
	d.stopLinger = d.later(linger, func() {
		if !d.panel.Closed() {
			return
		}
		d.stopLinger = nil
		if d.made {
			d.stage.Drop()
		}
		d.forget()
		if !d.main {
			d.leave()
		}
	})
}

// forget is the panel window no longer there.
func (d *desk) forget() {
	d.stayLonger()
	d.stopAwait()
	d.made, d.height = false, 0
	d.panel.Gone()
}

func (d *desk) stayLonger() {
	if d.stopLinger != nil {
		d.stopLinger()
		d.stopLinger = nil
	}
}

// await bounds the wait for the first drawing.
func (d *desk) await() {
	if d.stopLoad != nil {
		return
	}
	d.stopLoad = d.later(loadWait, func() {
		d.stopLoad = nil
		if d.height > 0 {
			return
		}
		if !d.main {
			d.ended = true
			d.stage.Fail()
			return
		}
		// The click still leads somewhere.
		if d.made {
			d.stage.Drop()
		}
		d.forget()
		d.openMain()
	})
}

func (d *desk) stopAwait() {
	if d.stopLoad != nil {
		d.stopLoad()
		d.stopLoad = nil
	}
}

// later runs f under the lock after d, unless cancelled first: a timer that has
// already fired waits for the lock and then does nothing.
func (d *desk) later(after time.Duration, f func()) func() {
	cancelled := false // under mu
	stop := d.stage.After(after, func() {
		d.do(func() {
			if !cancelled {
				f()
			}
		})
	})
	return func() {
		cancelled = true
		stop()
	}
}

func (d *desk) leave() {
	d.stayLonger()
	d.stopAwait()
	d.ended = true
	d.stage.Leave(d.seen)
}
