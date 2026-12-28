package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"ohmytai/desktop/internal/flyout"
)

// boards writes down what the desk asks for, and keeps its timers until the
// test lets the time pass.
type boards struct {
	did    []string
	timers []*timer
	now    time.Time
}

type timer struct {
	at        time.Time
	f         func()
	cancelled bool
}

func (b *boards) say(format string, a ...any) { b.did = append(b.did, fmt.Sprintf(format, a...)) }
func (b *boards) Main()                       { b.say("main") }
func (b *boards) Load()                       { b.say("load") }
func (b *boards) Show(_ flyout.Click, h int, fresh bool) {
	b.say("show %d %v", h, fresh)
}
func (b *boards) Hide()             { b.say("hide") }
func (b *boards) Drop()             { b.say("drop") }
func (b *boards) Leave(seen uint64) { b.say("leave %d", seen) }
func (b *boards) Fail()             { b.say("fail") }
func (b *boards) After(d time.Duration, f func()) func() {
	t := &timer{at: b.now.Add(d), f: f}
	b.timers = append(b.timers, t)
	return func() { t.cancelled = true }
}

func (b *boards) pass(d time.Duration) {
	b.now = b.now.Add(d)
	for _, t := range slices.Clone(b.timers) {
		if !t.cancelled && !t.at.After(b.now) {
			t.cancelled = true
			t.f()
		}
	}
}

func (b *boards) took(t *testing.T, want ...string) {
	t.Helper()
	if got := strings.Join(b.did, ", "); got != strings.Join(want, ", ") {
		t.Fatalf("did %q, want %q", got, strings.Join(want, ", "))
	}
	b.did = nil
}

func setup(panelOnly bool) (*desk, *boards) {
	b := &boards{now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)}
	d := newDesk(b)
	d.start(panelOnly)
	return d, b
}

// click is a use of the icon at the time of the boards.
func click(d *desk, b *boards, n uint64) {
	d.ask(flyout.Ask{Ask: n, Click: flyout.Click{DownAt: b.now.UnixMilli()}})
}

func TestPanelAloneComesAndGoes(t *testing.T) {
	d, b := setup(true)
	b.took(t)
	click(d, b, 1)
	b.took(t, "load")
	b.pass(time.Second)
	d.drawn(320)
	b.took(t, "show 320 true")
	// Another height while open: placed anew, not opened anew.
	d.drawn(340)
	b.took(t, "show 340 false")
	d.escape()
	b.took(t, "hide")
	// A second look within the time it is kept is there at once, and the time
	// starts over.
	b.pass(linger - time.Second)
	click(d, b, 2)
	b.took(t, "show 340 true")
	b.pass(time.Hour)
	b.took(t)
	click(d, b, 3)
	b.took(t, "hide")
	b.pass(linger)
	b.took(t, "drop", "leave 3")
	// What still comes in is for the next process.
	click(d, b, 4)
	d.focus(5)
	b.took(t)
}

func TestTheClickThatTookTheFocus(t *testing.T) {
	d, b := setup(true)
	click(d, b, 1)
	d.drawn(300)
	b.pass(2 * time.Second)
	b.did = nil
	down := b.now.UnixMilli()
	d.blur(b.now.Add(20 * time.Millisecond))
	b.took(t, "hide")
	d.ask(flyout.Ask{Ask: 2, Click: flyout.Click{DownAt: down}})
	b.took(t)
	b.pass(time.Second)
	click(d, b, 3)
	b.took(t, "show 300 true")
}

func TestClosedAgainWhileLoading(t *testing.T) {
	d, b := setup(true)
	click(d, b, 1)
	click(d, b, 2)
	b.took(t, "load", "hide")
	d.drawn(300)
	b.took(t)
	b.pass(linger)
	b.took(t, "drop", "leave 2")

	d, b = setup(true)
	click(d, b, 1)
	click(d, b, 2)
	click(d, b, 3)
	b.took(t, "load", "hide") // the window is being made already
	d.drawn(300)
	b.took(t, "show 300 true")
}

func TestMainAndPanelInOneProcess(t *testing.T) {
	d, b := setup(false)
	b.took(t, "main")
	click(d, b, 1)
	d.drawn(300)
	b.took(t, "load", "show 300 true")
	// The panel's button: the main window forward, the panel away.
	d.toMain()
	b.took(t, "hide", "main")
	b.pass(linger)
	b.took(t, "drop") // the main window keeps the process
	click(d, b, 2)
	d.drawn(300)
	b.took(t, "load", "show 300 true")
	d.focus(3)
	b.took(t, "hide", "main")
	// The main window closed while the panel is kept: nothing remains.
	d.mainClosed()
	b.took(t, "leave 3")
}

func TestMainClosedWithoutAPanel(t *testing.T) {
	d, b := setup(false)
	d.mainClosed()
	b.took(t, "main", "leave 0")
}

func TestMainClosedUnderAnOpenPanel(t *testing.T) {
	d, b := setup(false)
	click(d, b, 1)
	d.drawn(300)
	d.mainClosed()
	b.took(t, "main", "load", "show 300 true")
	d.escape()
	b.pass(linger)
	b.took(t, "hide", "drop", "leave 1")
}

func TestMainFromAProcessThatHadOnlyThePanel(t *testing.T) {
	d, b := setup(true)
	click(d, b, 1)
	d.drawn(300)
	d.focus(2) // a double click on the icon
	b.took(t, "load", "show 300 true", "hide", "main")
	b.pass(linger)
	b.took(t, "drop")
	d.mainClosed()
	b.took(t, "leave 2")
}

func TestAPanelThatDoesNotComeUp(t *testing.T) {
	d, b := setup(true)
	click(d, b, 1)
	b.pass(loadWait)
	b.took(t, "load", "fail")

	// Nor when the request never arrives.
	_, b = setup(true)
	b.pass(loadWait)
	b.took(t, "fail")

	// With a main window there, the click brings that forward instead.
	d, b = setup(false)
	click(d, b, 1)
	b.pass(loadWait)
	b.took(t, "main", "load", "drop", "main")
	click(d, b, 2) // and the next one tries again
	b.took(t, "load")
}

func TestThePanelWindowClosedFromOutside(t *testing.T) {
	d, b := setup(true)
	click(d, b, 1)
	d.drawn(300)
	d.panelClosed()
	b.took(t, "load", "show 300 true", "leave 1")

	d, b = setup(false)
	click(d, b, 1)
	d.drawn(300)
	d.panelClosed()
	click(d, b, 2)
	b.took(t, "main", "load", "show 300 true", "load")
}

func TestRequestsBeforeThereIsADesk(t *testing.T) {
	var in inbox
	in.take("ui.panel", []byte(`{"ask":1,"click":{"downAt":1}}`))
	in.take("status.changed", []byte(`{}`))
	in.take("ui.focus", []byte(`{"ask":2}`))
	d, b := setup(true)
	in.open(d)
	b.took(t, "load", "hide", "main")
	in.take("ui.panel", []byte(`not a click`))
	in.take("ui.focus", []byte(`{}`))
	b.took(t, "main")
}

// Closed before it was ever drawn: nothing comes of it later, the main window
// least of all.
func TestClosedBeforeTheFirstDrawing(t *testing.T) {
	d, b := setup(true)
	click(d, b, 1)
	click(d, b, 2)
	b.took(t, "load", "hide")
	b.pass(loadWait)
	b.took(t)
	b.pass(linger)
	b.took(t, "drop", "leave 2")

	// Opened again while it still loads, it is waited for again.
	d, b = setup(true)
	click(d, b, 1)
	click(d, b, 2)
	b.pass(time.Second)
	click(d, b, 3)
	b.took(t, "load", "hide")
	b.pass(loadWait)
	b.took(t, "fail")
}
