package ipc

import (
	"errors"
	"net"
	"sync"
)

// MemListener is an in-memory transport (net.Pipe) with the same one-at-a-
// time semantics as a single pipe instance. Used by tests and by nothing in
// production.
type MemListener struct {
	ch     chan net.Conn
	once   sync.Once
	closed chan struct{}
}

func NewMemListener() *MemListener {
	return &MemListener{ch: make(chan net.Conn), closed: make(chan struct{})}
}

var ErrListenerClosed = errors.New("ipc: listener closed")

func (l *MemListener) Accept() (Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, ErrListenerClosed
	}
}

func (l *MemListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

// Dial returns the client end; it blocks until the server accepts (as a
// busy single-instance pipe would).
func (l *MemListener) Dial() (Conn, error) {
	a, b := net.Pipe()
	select {
	case l.ch <- a:
		return b, nil
	case <-l.closed:
		return nil, ErrListenerClosed
	}
}
