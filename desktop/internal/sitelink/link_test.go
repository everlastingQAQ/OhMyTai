package sitelink

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/desktop/internal/browserwire"
)

// helper is the other end of one connection.
type helper struct {
	t    *testing.T
	conn net.Conn
	mu   sync.Mutex
	got  []browserwire.Down
	news chan struct{}
	done chan struct{} // closed when the link has let go of it
}

func join(t *testing.T, l *Link, who Peer) *helper {
	t.Helper()
	mine, theirs := net.Pipe()
	h := &helper{t: t, conn: theirs, news: make(chan struct{}, 1024), done: make(chan struct{})}
	go func() { defer close(h.done); l.Serve(mine, who) }()
	go func() {
		for {
			body, err := browserwire.Read(theirs)
			if err != nil {
				return
			}
			d, err := browserwire.ParseDown(body)
			if err != nil {
				return
			}
			h.mu.Lock()
			h.got = append(h.got, d)
			h.mu.Unlock()
			h.news <- struct{}{}
		}
	}()
	t.Cleanup(func() { theirs.Close(); <-h.done })
	h.wait()
	return h
}

// wait returns the next thing said to the helper that was not yet returned.
func (h *helper) wait() browserwire.Down {
	h.t.Helper()
	select {
	case <-h.news:
	case <-time.After(5 * time.Second):
		h.t.Fatal("nothing was said")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	d := h.got[0]
	h.got = h.got[1:]
	return d
}

// say sends a site, twice: the second is taken only once the first is in.
func (h *helper) say(host string, ask uint32) {
	h.t.Helper()
	for range 2 {
		if err := browserwire.Write(h.conn, browserwire.Up{Ver: "1.0.0", Host: host, Ask: ask}); err != nil {
			h.t.Fatal(err)
		}
	}
}

var (
	chrome = Peer{Process: Process{PID: 10, Born: 100}, Browser: "chrome"}
	edge   = Peer{Process: Process{PID: 20, Born: 200}, Browser: "edge"}
)

func front(l *Link, p Peer) string { return l.Front(context.Background(), p.PID, p.Born, false) }

// ask has the link ask anew and answers as told, "-" for not at all.
func ask(t *testing.T, l *Link, who Peer, helpers []*helper, answers ...string) string {
	t.Helper()
	got := make(chan string, 1)
	go func() { got <- l.Front(context.Background(), who.PID, who.Born, true) }()
	for i, h := range helpers {
		d := h.wait()
		if answers[i] != "-" {
			h.say(answers[i], d.Ask)
		}
	}
	return <-got
}

func TestAnswersCountForTheQuestionAsked(t *testing.T) {
	l := New("1.2.3")
	if ask(t, l, chrome, nil) != "" || front(l, chrome) != "" || len(l.Connected()) != 0 {
		t.Fatal("something out of nothing")
	}
	h := join(t, l, chrome)
	// Said without having been asked about the round: not yet counted.
	h.say("early.example", 0)
	if got := front(l, chrome); got != "" {
		t.Fatal(got)
	}
	h.say("a.example", 1)
	if front(l, chrome) != "a.example" || !l.Connected()["chrome"] || l.Connected()["edge"] {
		t.Fatal(front(l, chrome), l.Connected())
	}
	// A change of tab is said unasked and holds.
	h.say("b.example", 0)
	if got := front(l, chrome); got != "b.example" {
		t.Fatal(got)
	}
	// Another window: what was said before it does not carry over.
	began := time.Now()
	if got := ask(t, l, chrome, []*helper{h}, "-"); got != "" || time.Since(began) < patience {
		t.Fatal("kept without an answer", got)
	}
	if got := ask(t, l, chrome, []*helper{h}, "c.example"); got != "c.example" {
		t.Fatal(got)
	}
	// An answer to an earlier question is none to this one.
	got := make(chan string, 1)
	go func() { got <- l.Front(context.Background(), chrome.PID, chrome.Born, true) }()
	d := h.wait()
	h.say("late.example", d.Ask-1)
	if v := <-got; v != "" {
		t.Fatal(v)
	}
	// Another process, or the same number for another one, is not this one.
	if front(l, edge) != "" || l.Front(context.Background(), chrome.PID, chrome.Born+1, false) != "" {
		t.Fatal("of another process")
	}
}

func TestTwoProfiles(t *testing.T) {
	l := New("1.0.0")
	a, b := join(t, l, chrome), join(t, l, chrome)
	both := []*helper{a, b}
	// The one whose window is not in front says none.
	if got := ask(t, l, chrome, both, "a.example", ""); got != "a.example" {
		t.Fatal(got)
	}
	if got := ask(t, l, chrome, both, "", "b.example"); got != "b.example" {
		t.Fatal(got)
	}
	// Both claiming the front: in doubt, none.
	if got := ask(t, l, chrome, both, "a.example", "b.example"); got != "" {
		t.Fatal(got)
	}
	if got := ask(t, l, chrome, both, "", ""); got != "" {
		t.Fatal(got)
	}
}

func TestALostConnectionClearsAtOnce(t *testing.T) {
	l := New("1.0.0")
	changed := make(chan struct{}, 16)
	l.Changed = func() { changed <- struct{}{} }
	h := join(t, l, chrome)
	h.say("a.example", 1)
	<-changed
	if front(l, chrome) != "a.example" {
		t.Fatal("not there")
	}
	h.conn.Close()
	<-h.done
	<-changed
	if front(l, chrome) != "" || len(l.Connected()) != 0 {
		t.Fatal("kept", front(l, chrome))
	}
}

func TestWhatIsNoMessageEndsTheConnection(t *testing.T) {
	for _, bad := range []string{`{"ver":"1.0.0","host":"a.example/secret"}`, `{"ver":"1.0.0","host":"a.example","url":"x"}`, "secret"} {
		l := New("1.0.0")
		h := join(t, l, chrome)
		h.say("a.example", 1)
		_, _ = h.conn.Write(append(binary.LittleEndian.AppendUint32(nil, uint32(len(bad))), bad...))
		select {
		case <-h.done:
		case <-time.After(5 * time.Second):
			t.Fatal("still connected", bad)
		}
		if front(l, chrome) != "" {
			t.Fatal("kept after", bad)
		}
	}
}

func TestOffIsSaid(t *testing.T) {
	l := New("1.0.0")
	h := join(t, l, chrome)
	l.Close(true)
	if d := h.wait(); !d.Off {
		t.Fatal(d)
	}
	<-h.done
}

// Whatever comes and goes, a site is only told if a connected profile of that
// very process said it in answer to the question now open, and no other that
// did says another.
func TestOnlyWhatWasSaidToTheQuestionOpen(t *testing.T) {
	sites := []string{"", "a.example", "b.example"}
	processes := []Peer{chrome, edge}
	type state struct {
		h        *helper
		who      Peer
		host     string
		answered uint32
		asked    uint32
	}
	told := 0
	for run := range 60 {
		r := rand.New(rand.NewPCG(434, uint64(run)))
		l := New("1.0.0")
		var peers []*state
		round := map[Process]uint32{}
		for step := range 60 {
			switch r.IntN(8) {
			case 0:
				if len(peers) < 4 {
					who := processes[r.IntN(2)]
					mine, theirs := net.Pipe()
					h := &helper{t: t, conn: theirs, news: make(chan struct{}, 1024), done: make(chan struct{})}
					go func() { defer close(h.done); l.Serve(mine, who) }()
					go func() {
						for {
							body, err := browserwire.Read(theirs)
							if err != nil {
								return
							}
							d, _ := browserwire.ParseDown(body)
							h.mu.Lock()
							h.got = append(h.got, d)
							h.mu.Unlock()
							h.news <- struct{}{}
						}
					}()
					d := h.wait()
					round[who.Process] = d.Ask
					peers = append(peers, &state{h: h, who: who, asked: d.Ask})
				}
			case 1:
				if len(peers) > 0 {
					i := r.IntN(len(peers))
					p := peers[i]
					p.h.conn.Close()
					<-p.h.done
					peers = append(peers[:i], peers[i+1:]...)
					left := false
					for _, q := range peers {
						left = left || q.who.Process == p.who.Process
					}
					if !left {
						delete(round, p.who.Process)
					}
				}
			case 2, 3, 4:
				if len(peers) > 0 {
					p := peers[r.IntN(len(peers))]
					host := sites[r.IntN(3)]
					with := []uint32{0, p.asked, p.asked - 1}[r.IntN(3)]
					p.h.say(host, with)
					p.host = host
					if with != 0 && with == round[p.who.Process] {
						p.answered = with
					}
				}
			case 5:
				who := processes[r.IntN(2)]
				ctx, cancel := context.WithCancel(context.Background())
				cancel() // ask, and do not wait
				if got := l.Front(ctx, who.PID, who.Born, true); got != "" && len(peers) == 0 {
					t.Fatal(got)
				}
				for _, p := range peers {
					if p.who.Process == who.Process {
						p.asked = p.h.wait().Ask
						round[who.Process] = p.asked
					}
				}
			default:
				who := processes[r.IntN(2)]
				want, doubt := "", false
				for _, p := range peers {
					if p.who.Process != who.Process || p.answered != round[who.Process] || p.host == "" {
						continue
					}
					doubt = doubt || want != "" && want != p.host
					want = p.host
				}
				if doubt {
					want = ""
				}
				if got := front(l, who); got != want {
					t.Fatalf("run %d step %d: %q, want %q", run, step, got, want)
				}
				if want != "" {
					told++
				}
			}
		}
		for _, p := range peers {
			p.h.conn.Close()
			<-p.h.done
		}
	}
	if told < 50 {
		t.Fatal("too little to say anything", told)
	}
}

type pipes struct {
	mu   sync.Mutex
	open map[int]*listener
}

type listener struct {
	in     chan net.Conn
	closed chan struct{}
	once   sync.Once
	gone   func()
}

func (l *listener) Accept() (io.ReadWriteCloser, error) {
	select {
	case c := <-l.in:
		return c, nil
	case <-l.closed:
		return nil, errors.New("closed")
	}
}

func (l *listener) Close() error {
	l.once.Do(func() { close(l.closed); l.gone() })
	return nil
}

func (p *pipes) listen(slot int) (Listener, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open[slot] != nil {
		return nil, errors.New("held")
	}
	l := &listener{in: make(chan net.Conn), closed: make(chan struct{})}
	l.gone = func() { p.mu.Lock(); delete(p.open, slot); p.mu.Unlock() }
	p.open[slot] = l
	return l, nil
}

func (p *pipes) count() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.open) }

// connect reaches the first slot that takes it within a moment.
func (p *pipes) connect() net.Conn {
	mine, theirs := net.Pipe()
	for range 500 {
		p.mu.Lock()
		var all []*listener
		for _, l := range p.open {
			all = append(all, l)
		}
		p.mu.Unlock()
		for _, l := range all {
			select {
			case l.in <- mine:
				return theirs
			case <-time.After(time.Millisecond):
			}
		}
		time.Sleep(time.Millisecond)
	}
	return nil
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

func TestOneSlotWaitsAndNoMoreThanThereAre(t *testing.T) {
	p := &pipes{open: map[int]*listener{}}
	link := New("1.0.0")
	s := &Slots{Open: p.listen, Link: link, Who: func(io.ReadWriteCloser) (Peer, bool) { return chrome, true }}
	if err := s.Start(); err != nil || p.count() != 1 {
		t.Fatal(err, p.count())
	}
	var conns []net.Conn
	for i := range browserwire.Slots {
		c := p.connect()
		if c == nil {
			t.Fatal("no slot for", i)
		}
		go io.Copy(io.Discard, c)
		conns = append(conns, c)
		until(t, "the spare", func() bool { return p.count() == min(i+2, browserwire.Slots) })
	}
	if p.connect() != nil {
		t.Fatal("one too many")
	}
	for _, c := range conns {
		c.Close()
	}
	until(t, "back to one", func() bool { return p.count() == 1 })
	done := make(chan struct{})
	go func() { s.Close(false); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("not closed")
	}
	if p.count() != 0 {
		t.Fatal(p.count())
	}
}

func TestAStrangerIsNotRead(t *testing.T) {
	p := &pipes{open: map[int]*listener{}}
	s := &Slots{Open: p.listen, Link: New("1.0.0"), Who: func(io.ReadWriteCloser) (Peer, bool) { return Peer{}, false }}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Close(false)
	c := p.connect()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal(err)
	}
}

type broken struct{}

func (broken) Accept() (io.ReadWriteCloser, error) { return nil, errors.New("broken") }
func (broken) Close() error                        { return nil }

// A pipe that keeps failing is not opened again at once, and a pause under way
// does not hold up Close.
func TestAFailingAcceptIsNotTriedAtOnce(t *testing.T) {
	var opened atomic.Int32
	s := &Slots{Open: func(int) (Listener, error) { opened.Add(1); return broken{}, nil }, Link: New("1.0.0"),
		Who: func(io.ReadWriteCloser) (Peer, bool) { return Peer{}, false }}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if n := opened.Load(); n != 1 {
		t.Fatal("opened", n)
	}
	began := time.Now()
	s.Close(false)
	if took := time.Since(began); took > retry/2 {
		t.Fatal("closing took", took)
	}
}

// silent reports that nothing more was said to h: the next thing it hears is
// what is said now.
func silent(t *testing.T, l *Link, h *helper) {
	t.Helper()
	l.Close(true)
	if d := h.wait(); d != (browserwire.Down{Off: true}) {
		t.Fatal("something was said first", d)
	}
}

func TestIconsAreAskedOnceAndOnlyThoseAreTaken(t *testing.T) {
	l := New("1.0.0")
	now := time.Unix(1000, 0)
	l.now = func() time.Time { return now }
	var got []string
	took := make(chan struct{}, 16)
	l.Got = func(host string, png []byte) { got = append(got, host+" "+string(png)); took <- struct{}{} }
	who := chrome
	who.Icons = true
	h := join(t, l, who)
	want := func(host string) { l.Want(who.PID, who.Born, host) }
	icon := func(of, png string) {
		t.Helper()
		if err := browserwire.Write(h.conn, browserwire.Icon{Ver: "1.0.0", Of: of, PNG: []byte(png)}); err != nil {
			t.Fatal(err)
		}
	}
	h.say("a.example", 1)
	want("b.example") // not the site it has in front
	want("a.example")
	if d := h.wait(); d != (browserwire.Down{Want: "a.example"}) {
		t.Fatal(d)
	}
	now = now.Add(time.Minute)
	want("a.example") // once
	// Another site, but too soon after the last one; later it goes.
	h.say("b.example", 0)
	want("b.example")
	h.wait()
	h.say("c.example", 0)
	want("c.example")
	now = now.Add(askGap)
	want("c.example")
	if d := h.wait(); d != (browserwire.Down{Want: "c.example"}) {
		t.Fatal(d)
	}
	// Only answers are taken, each once; an answer of nobody's question and a
	// second one change nothing and end nothing.
	icon("d.example", "unasked")
	icon("a.example", "one")
	icon("a.example", "two")
	h.say("c.example", 0)
	<-took
	if len(got) != 1 || got[0] != "a.example one" || len(took) != 0 {
		t.Fatal(got)
	}
	if front(l, who) != "c.example" {
		t.Fatal("an icon took a site's place", front(l, who))
	}
	// Let again, an answered one is asked for once more; one still waited for is
	// not.
	l.Again("a.example")
	l.Again("c.example")
	now = now.Add(askGap)
	want("c.example")
	h.say("a.example", 0)
	want("a.example")
	if d := h.wait(); d != (browserwire.Down{Want: "a.example"}) {
		t.Fatal(d)
	}
	silent(t, l, h)
}

func TestIconsAreNotAskedOfWhatCannotGiveThem(t *testing.T) {
	for name, c := range map[string]struct {
		icons bool
		ver   string
		stale bool
	}{
		"an earlier helper":      {false, "1.0.0", false},
		"an earlier extension":   {true, "0.9.0", false},
		"the window has changed": {true, "1.0.0", true},
	} {
		l := New("1.0.0")
		who := chrome
		who.Icons = c.icons
		h := join(t, l, who)
		for range 2 {
			if err := browserwire.Write(h.conn, browserwire.Up{Ver: c.ver, Host: "a.example", Ask: 1}); err != nil {
				t.Fatal(err)
			}
		}
		if c.stale {
			ask(t, l, who, []*helper{h}, "-")
		}
		l.Want(who.PID, who.Born, "a.example")
		l.Want(edge.PID, edge.Born, "a.example")
		t.Log(name)
		silent(t, l, h)
	}
}
