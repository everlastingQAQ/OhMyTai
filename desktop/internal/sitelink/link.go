// Package sitelink is the background's end of the helpers: it holds their
// connections and says which site is in front of a browser process. It knows
// the helpers only by package browserwire, and nothing of what is recorded.
//
// An answer counts only for the question it answers. Whenever the window in
// front changes, every profile of that browser is asked anew, and until one
// has said otherwise there is no site: none is ever carried over.
//
// Icons are asked for and handed on; an answer about a site never waits for
// one.
package sitelink

import (
	"context"
	"io"
	"sync"
	"time"

	"ohmytai/desktop/internal/browserwire"
)

// Process is a browser's process: the number and when it started.
type Process struct {
	PID  uint32
	Born uint64
}

// Peer is who is at the other end of a connection, as the system says it.
type Peer struct {
	Process
	Browser string // "chrome" or "edge"
	// Icons: the helper is of this build, so it can carry them.
	Icons bool
}

// patience is how long a question about a changed window may hold the one who
// asks; an answer takes a few milliseconds.
const patience = 150 * time.Millisecond

// One connection is asked for at most one icon in this time, and for each site
// once until Again; what it was asked for is forgotten after so many.
const (
	askGap    = 500 * time.Millisecond
	askedMost = 512
)

// Link holds the connections.
type Link struct {
	// Changed is told when a helper arrives or leaves. It must not block.
	Changed func()
	// Got is handed an icon that was asked for. It must not block.
	Got func(host string, png []byte)

	now func() time.Time // tests replace it

	mu     sync.Mutex
	peers  map[*peer]bool
	rounds map[Process]uint32
	heard  chan struct{} // closed and replaced at every answer and loss
	have   string        // version of the extension's files
}

type peer struct {
	Peer
	send  chan browserwire.Down
	close func()
	host  string
	seen  uint32 // the round it last answered
	said  bool   // it has spoken at all
	ver   string // of the extension
	// asked: the sites whose icon it was asked for; true until it answers.
	asked     map[string]bool
	lastAsked time.Time
}

// New makes a link that tells each extension that its files are of version have.
func New(have string) *Link {
	return &Link{peers: map[*peer]bool{}, rounds: map[Process]uint32{}, heard: make(chan struct{}), have: have, now: time.Now}
}

// Serve talks to one helper until the connection ends or says something that
// is not a message. It closes conn.
func (l *Link) Serve(conn io.ReadWriteCloser, who Peer) {
	p := &peer{Peer: who, send: make(chan browserwire.Down, 16), close: func() { _ = conn.Close() }, asked: map[string]bool{}}
	written := make(chan struct{})
	go func() {
		defer close(written)
		for down := range p.send {
			if browserwire.Write(conn, down) != nil {
				p.close()
				return
			}
			if down.Off {
				// Closing at once could take the message with it: the helper
				// leaves by itself.
				time.AfterFunc(time.Second, p.close)
			}
		}
	}()

	l.mu.Lock()
	l.peers[p] = true
	p.push(browserwire.Down{Ask: max(l.rounds[who.Process], 1), Have: l.have})
	l.rounds[who.Process] = max(l.rounds[who.Process], 1)
	l.mu.Unlock()

	for {
		body, err := browserwire.ReadUp(conn)
		if err != nil {
			break
		}
		up, err := browserwire.ParseUp(body)
		if err != nil {
			icon, err := browserwire.ParseIcon(body)
			if err != nil {
				break
			}
			l.icon(p, icon)
			continue
		}
		l.mu.Lock()
		first := !p.said
		p.said, p.host, p.ver = true, up.Host, up.Ver
		if up.Ask != 0 && up.Ask == l.rounds[p.Process] {
			p.seen = up.Ask
		}
		l.signal()
		l.mu.Unlock()
		if first {
			l.changed()
		}
	}

	l.mu.Lock()
	delete(l.peers, p)
	close(p.send)
	l.forget(p.Process)
	l.signal()
	l.mu.Unlock()
	p.close()
	<-written
	l.changed()
}

// Front is the site in front of the browser process, "" when that is not
// known. fresh: the window in front has changed since the last question, so
// only what is said from now on counts; Front waits a moment for it.
func (l *Link) Front(ctx context.Context, pid uint32, born uint64, fresh bool) string {
	browser := Process{PID: pid, Born: born}
	l.mu.Lock()
	if fresh {
		asked := false
		round := l.rounds[browser] + 1
		for p := range l.peers {
			if p.Process == browser {
				p.push(browserwire.Down{Ask: round})
				asked = true
			}
		}
		if !asked {
			l.mu.Unlock()
			return ""
		}
		l.rounds[browser] = round
		timer := time.NewTimer(patience)
		defer timer.Stop()
		for !l.answered(browser) {
			heard := l.heard
			l.mu.Unlock()
			select {
			case <-heard:
			case <-timer.C:
				l.mu.Lock()
				defer l.mu.Unlock()
				return l.front(browser)
			case <-ctx.Done():
				return ""
			}
			l.mu.Lock()
		}
	}
	defer l.mu.Unlock()
	return l.front(browser)
}

// Want asks for the icon of a site of the browser process: of a profile that
// has this very site in front, and whose extension and helper can give it.
func (l *Link) Want(pid uint32, born uint64, host string) {
	browser := Process{PID: pid, Born: born}
	l.mu.Lock()
	defer l.mu.Unlock()
	for p := range l.peers {
		if p.Process != browser || !p.Icons || p.ver != l.have || p.host != host || p.seen != l.rounds[browser] {
			continue
		}
		now := l.now()
		if _, asked := p.asked[host]; asked || now.Sub(p.lastAsked) < askGap {
			continue
		}
		if len(p.asked) >= askedMost {
			clear(p.asked)
		}
		p.asked[host], p.lastAsked = true, now
		p.push(browserwire.Down{Want: host})
	}
}

// Again lets host be asked for once more where it has been answered, so that
// an icon removed later comes back on the same connection.
func (l *Link) Again(host string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for p := range l.peers {
		if asked, ok := p.asked[host]; ok && !asked {
			delete(p.asked, host)
		}
	}
}

// icon hands on an answer to Want; one that was not asked for is dropped.
func (l *Link) icon(p *peer, icon browserwire.Icon) {
	l.mu.Lock()
	asked := p.asked[icon.Of]
	if asked {
		p.asked[icon.Of] = false
	}
	l.mu.Unlock()
	if asked && l.Got != nil {
		l.Got(icon.Of, icon.PNG)
	}
}

// front is the one site the profiles that have answered agree on: those that
// are not in front say none.
func (l *Link) front(browser Process) string {
	host, round := "", l.rounds[browser]
	for p := range l.peers {
		if p.Process != browser || p.seen != round || p.host == "" {
			continue
		}
		if host != "" && host != p.host {
			return ""
		}
		host = p.host
	}
	return host
}

func (l *Link) answered(browser Process) bool {
	for p := range l.peers {
		if p.Process == browser && p.seen != l.rounds[browser] {
			return false
		}
	}
	return true
}

// Connected lists the browsers that have an extension talking.
func (l *Link) Connected() map[string]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]bool{}
	for p := range l.peers {
		if p.said {
			out[p.Browser] = true
		}
	}
	return out
}

// Close drops every connection. off tells the helpers to end rather than to
// wait for another try.
func (l *Link) Close(off bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for p := range l.peers {
		if off {
			p.push(browserwire.Down{Off: true})
		} else {
			p.close()
		}
	}
}

// push never waits: a helper that does not read is dropped.
func (p *peer) push(d browserwire.Down) {
	select {
	case p.send <- d:
	default:
		p.close()
	}
}

func (l *Link) forget(browser Process) {
	for p := range l.peers {
		if p.Process == browser {
			return
		}
	}
	delete(l.rounds, browser)
}

func (l *Link) signal() {
	close(l.heard)
	l.heard = make(chan struct{})
}

func (l *Link) changed() {
	if l.Changed != nil {
		l.Changed()
	}
}
