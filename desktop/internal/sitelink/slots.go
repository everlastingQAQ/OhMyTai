package sitelink

import (
	"errors"
	"io"
	"sync"
	"time"

	"ohmytai/desktop/internal/browserwire"
)

// Listener accepts one connection at a time, as a pipe of a single instance
// does: the next is accepted once the last has ended.
type Listener interface {
	Accept() (io.ReadWriteCloser, error)
	Close() error
}

// Slots serves up to browserwire.Slots helpers at once, a listener for each.
// Only one more than are connected waits at any time.
type Slots struct {
	// Open makes the listener of a slot.
	Open func(slot int) (Listener, error)
	// Who says which browser a connection comes from. false: it is not one of
	// our helpers, and is closed before a byte is read.
	Who  func(io.ReadWriteCloser) (Peer, bool)
	Link *Link

	mu sync.Mutex
	// stop is closed by Close.
	stop    chan struct{}
	open    map[int]Listener
	busy    map[int]bool
	closed  bool
	serving sync.WaitGroup
}

var errNoSlot = errors.New("sitelink: no pipe could be opened")

// retry is waited out after a failing Accept: the listener opened in its place
// may fail at once again.
const retry = time.Second

// Start begins to listen.
func (s *Slots) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open, s.busy, s.closed, s.stop = map[int]Listener{}, map[int]bool{}, false, make(chan struct{})
	s.spare()
	if len(s.open) == 0 {
		return errNoSlot
	}
	return nil
}

// spare keeps one slot listening with nobody on it, while one is left.
func (s *Slots) spare() {
	if s.closed {
		return
	}
	for slot := range s.open {
		if !s.busy[slot] {
			return
		}
	}
	for slot := range browserwire.Slots {
		if s.open[slot] != nil {
			continue
		}
		l, err := s.Open(slot)
		if err != nil {
			continue // held by someone else: take the next
		}
		s.open[slot] = l
		s.serving.Add(1)
		go s.serve(slot, l, s.stop)
		return
	}
}

func (s *Slots) serve(slot int, l Listener, stop <-chan struct{}) {
	defer s.serving.Done()
	for {
		conn, err := l.Accept()
		if err != nil {
			select {
			case <-stop:
			case <-time.After(retry):
			}
			break
		}
		who, ok := s.Who(conn)
		if !ok {
			_ = conn.Close()
			continue
		}
		s.mu.Lock()
		s.busy[slot] = true
		s.spare()
		s.mu.Unlock()
		s.Link.Serve(conn, who)
		s.mu.Lock()
		s.busy[slot] = false
		// Another already waits: this one is not needed.
		extra := s.closed
		for other := range s.open {
			extra = extra || other != slot && !s.busy[other]
		}
		s.mu.Unlock()
		if extra {
			break
		}
	}
	s.mu.Lock()
	if s.open[slot] == l {
		delete(s.open, slot)
	}
	s.spare()
	s.mu.Unlock()
	_ = l.Close()
}

// Close stops listening and drops the helpers; off ends them.
func (s *Slots) Close(off bool) {
	s.mu.Lock()
	if s.open == nil || s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.stop)
	idle := []Listener{}
	held := []Listener{}
	for slot, l := range s.open {
		if s.busy[slot] {
			held = append(held, l)
		} else {
			idle = append(idle, l)
		}
	}
	s.mu.Unlock()
	for _, l := range idle {
		_ = l.Close()
	}
	s.Link.Close(off)
	done := make(chan struct{})
	go func() { s.serving.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		for _, l := range held {
			_ = l.Close()
		}
		<-done
	}
}
