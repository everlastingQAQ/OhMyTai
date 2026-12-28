// Package browserhost is the helper a browser starts for the extension. It
// passes what the extension says on to OhMyTai while OhMyTai runs, and waits
// while it does not. It never starts it, keeps nothing and writes no log.
//
// It knows its two neighbours only by package browserwire.
package browserhost

import (
	"errors"
	"io"
	"sync"
	"time"

	"ohmytai/desktop/internal/browserwire"
)

// Retry bounds the wait between two tries to reach OhMyTai.
const (
	RetryFirst = 250 * time.Millisecond
	RetryLast  = 3 * time.Second
)

var errOff = errors.New("browserhost: switched off")

// Relay runs until the browser closes browser.in, says something that is not
// a message, or OhMyTai says that the feature is off. dial returns a
// connection to OhMyTai, or an error while there is none.
type Relay struct {
	In   io.Reader
	Out  io.Writer
	Dial func() (io.ReadWriteCloser, error)
	// Retry replaces the waits between tries; tests only.
	Retry func(time.Duration) <-chan time.Time

	mu  sync.Mutex
	app io.ReadWriteCloser
}

// Run relays. It returns nil when the browser is done or the feature is off.
func (r *Relay) Run() error {
	gone := make(chan error, 2)
	stop := make(chan struct{})
	var once sync.Once
	end := func(err error) {
		once.Do(func() {
			gone <- err
			close(stop)
			r.drop(nil)
		})
	}
	go func() { end(r.fromBrowser()) }()
	go func() { end(r.fromApp(stop)) }()
	err := <-gone
	if errors.Is(err, io.EOF) || errors.Is(err, errOff) {
		return nil
	}
	return err
}

// fromBrowser checks each message and sends on only what browserwire knows of
// it, written anew. While OhMyTai is away it is dropped: OhMyTai asks when it
// is back.
func (r *Relay) fromBrowser() error {
	for {
		body, err := browserwire.ReadUp(r.In)
		if err != nil {
			return err
		}
		message, err := parse(body)
		if err != nil {
			return err
		}
		r.mu.Lock()
		app := r.app
		r.mu.Unlock()
		if app != nil && browserwire.Write(app, message) != nil {
			r.drop(app)
		}
	}
}

// parse reads a message of the extension, as the kind it is.
func parse(body []byte) (any, error) {
	if up, err := browserwire.ParseUp(body); err == nil {
		return up, nil
	}
	return browserwire.ParseIcon(body)
}

// fromApp connects, passes on what OhMyTai says, and connects again when the
// line is lost.
func (r *Relay) fromApp(stop <-chan struct{}) error {
	after := r.Retry
	if after == nil {
		after = time.After
	}
	wait := RetryFirst
	for {
		select {
		case <-stop:
			return nil
		default:
		}
		app, err := r.Dial()
		if err == nil {
			r.mu.Lock()
			r.app = app
			r.mu.Unlock()
			select {
			case <-stop: // ended while dialing
				r.drop(app)
				return nil
			default:
			}
			heard := false
			err = r.serve(app, &heard)
			r.drop(app)
			if err != nil {
				return err
			}
			if heard {
				wait = RetryFirst
			}
		}
		select {
		case <-stop:
			return nil
		case <-after(wait):
		}
		wait = min(wait*2, RetryLast)
	}
}

// serve reads one connection until it is lost. An error ends the helper.
func (r *Relay) serve(app io.Reader, heard *bool) error {
	for {
		body, err := browserwire.Read(app)
		if err != nil {
			return nil
		}
		down, err := browserwire.ParseDown(body)
		if err != nil {
			return nil
		}
		*heard = true
		if down.Off {
			return errOff
		}
		if err := browserwire.Write(r.Out, down); err != nil {
			return err
		}
	}
}

// drop closes the connection to OhMyTai: the given one, or any.
func (r *Relay) drop(only io.ReadWriteCloser) {
	r.mu.Lock()
	app := r.app
	if only != nil && app != only {
		r.mu.Unlock()
		return
	}
	r.app = nil
	r.mu.Unlock()
	if app != nil {
		_ = app.Close()
	}
}
