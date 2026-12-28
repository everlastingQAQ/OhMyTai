package flyout

import "time"

// Action is what the window has to do next.
type Action int

const (
	Nothing Action = iota
	Load           // make the panel, or wait for its first drawing
	Show           // put it on the screen, or place it anew
	Hide           // take it off the screen
)

type phase int

const (
	closed phase = iota
	loading
	open
)

// A click at the icon takes the focus from the panel before the click is
// heard of. blurSlack is how far the two clocks may be apart and still be the
// same click.
const blurSlack = 500 * time.Millisecond

// Panel is what the window process knows of its panel. The zero value: none.
type Panel struct {
	phase   phase
	drawn   bool
	blurred time.Time // when losing the focus closed it
}

// Open reports that the panel is on the screen.
func (p *Panel) Open() bool { return p.phase == open }

// Closed reports that it is neither on the screen nor on its way there.
func (p *Panel) Closed() bool { return p.phase == closed }

// Loading reports that it waits for its first drawing.
func (p *Panel) Loading() bool { return p.phase == loading }

// Click is a use of the icon: it opens a closed panel and closes an open one.
func (p *Panel) Click(c Click) Action {
	switch p.phase {
	case open, loading:
		p.phase = closed
		return Hide
	}
	if !p.blurred.IsZero() && p.blurred.UnixMilli() >= c.DownAt-blurSlack.Milliseconds() {
		p.blurred = time.Time{}
		return Nothing // this very click is what closed it
	}
	p.blurred = time.Time{}
	if p.drawn {
		p.phase = open
		return Show
	}
	p.phase = loading
	return Load
}

// Drawn is the page having drawn itself, the first time or at another size.
func (p *Panel) Drawn() Action {
	p.drawn = true
	if p.phase == closed {
		return Nothing
	}
	p.phase = open
	return Show
}

// Blur is the focus gone elsewhere.
func (p *Panel) Blur(now time.Time) Action {
	if p.phase != open {
		return Nothing
	}
	p.phase, p.blurred = closed, now
	return Hide
}

// Close is Esc, or the main window taking over.
func (p *Panel) Close() Action {
	if p.phase == closed {
		return Nothing
	}
	p.phase = closed
	return Hide
}

// Gone is the window having been ended.
func (p *Panel) Gone() { *p = Panel{blurred: p.blurred} }
