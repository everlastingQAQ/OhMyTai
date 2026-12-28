// Package uilink is the window process's side of the -ui pipe without
// Wails: connection, method allow list, event fan-out and the reconnect
// loop (01-design §6.3: 0.5, 1, 2, 4, 8, 10 s; the window never starts the
// background by itself). The ui package binds it to the page.
package uilink

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"ohmytai/desktop/internal/ipc"
)

// Connection states shown to the page.
const (
	Connected    = "connected"
	Disconnected = "disconnected"
	Mismatch     = "mismatch" // a background of another build answered
	Exiting      = "exiting"  // app.exiting received
)

// PageMethods are the methods the page may call through the window
// process. ui.status stays internal.
var PageMethods = map[string]bool{
	"status.get": true, "zone.get": true, "settings.get": true, "settings.update": true, "apps.describe": true,
	"consent.grant": true, "day.read": true, "days.read": true, "capture.setPaused": true, "notice.dismiss": true, "phase.retry": true, "ui.ready": true,
	"data.status": true, "data.restore": true, "data.discard": true,
	"names.read": true, "names.update": true, "suggestions.read": true, "corrections.read": true, "corrections.update": true,
	"websites.get": true, "websites.update": true, "websites.icons": true,
	"language.set": true,
}

// pickedMethods take the path of one of the user's files. The page cannot call
// them: the path has to come from a dialog of the window process.
var pickedMethods = map[string]bool{"data.backup": true, "data.export": true, "data.inspect": true}

// Ref identifies one successful handshake in this window. The epoch can
// repeat on a pipe reconnect. A generation is never reused, even then.
type Ref struct {
	Epoch      string `json:"epoch"`
	Generation uint64 `json:"generation"`
}

// Event adds the local connection identity only on the way to the page.
type Event struct {
	ipc.Event
	Ref
}

// ConnInfo is the connection snapshot for the page banner.
type ConnInfo struct {
	Ref
	State string `json:"state"`
	// Since is how long the current state has lasted, in milliseconds.
	SinceMs int64 `json:"sinceMs"`
	// CanStart is true after 10 s without a connection and only when the
	// background election mutex is gone (§6.3).
	CanStart bool `json:"canStart"`
	// Stopping: the mutex still exists, so a background is exiting or stuck.
	Stopping bool `json:"stopping"`
}

// Deps of a Link.
type Deps struct {
	Build    string
	Dial     func(timeout time.Duration) (ipc.Conn, error)
	BgExists func() bool
	OnEvent  func(Event)
	OnConn   func(ConnInfo)
	Now      func() time.Time
	Backoff  []time.Duration
	MaxIn    int
}

// Link keeps one client connected.
type Link struct {
	d Deps

	mu     sync.Mutex
	c      *ipc.Client
	ref    Ref
	done   chan struct{}
	state  string
	since  time.Time
	closed bool
	wake   chan struct{}
}

// ErrDisconnected is returned by Call without a connection.
var errNoConn = &ipc.Error{Code: ipc.CodeDisconnected, Retry: true}

// New creates a link. Start makes the first connection.
func New(d Deps) *Link {
	if d.Now == nil {
		d.Now = time.Now
	}
	if len(d.Backoff) == 0 {
		d.Backoff = []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second}
	}
	if d.MaxIn == 0 {
		d.MaxIn = ipc.UILimits().MaxOutRes
	}
	return &Link{d: d, state: Disconnected, since: d.Now(), wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// Start makes the first connection within timeout (retrying the dial) and
// then keeps the link alive. A bye from the server is returned as is.
func (l *Link) Start(timeout time.Duration) error {
	if err := l.connect(timeout, true); err != nil {
		return err
	}
	go l.loop()
	return nil
}

func (l *Link) connect(timeout time.Duration, first bool) error {
	conn, err := l.d.Dial(timeout)
	if err != nil {
		return err
	}
	// The reader starts in Dial. Publish the client and its identity before
	// forwarding even the first event sent immediately after welcome.
	ready := make(chan struct{})
	defer close(ready)
	var c *ipc.Client
	c, err = ipc.Dial(conn, ipc.RoleUI, l.d.Build, l.d.MaxIn, func(ev ipc.Event) {
		<-ready
		l.event(c, ev)
	})
	if err != nil {
		return err
	}
	l.mu.Lock()
	if l.closed || l.state == Exiting || l.c != nil {
		l.mu.Unlock()
		c.Close()
		return errNoConn
	}
	l.c, l.state, l.since = c, Connected, l.d.Now()
	l.ref = Ref{Epoch: c.Welcome.Epoch, Generation: l.ref.Generation + 1}
	select {
	case <-l.wake: // a click during the handshake is already satisfied
	default:
	}
	info := l.infoLocked()
	l.mu.Unlock()
	if !first && l.d.OnConn != nil {
		l.d.OnConn(info)
	}
	return nil
}

func (l *Link) event(c *ipc.Client, ev ipc.Event) {
	l.mu.Lock()
	if l.closed || l.c != c || l.state != Connected {
		l.mu.Unlock()
		return
	}
	if ev.N == "app.exiting" {
		l.state, l.since = Exiting, l.d.Now()
		// Acknowledge only after notifying the window. Peer EOF allows
		// normal shutdown to finish without flushing a named pipe.
		defer c.Close()
	}
	info := l.infoLocked()
	l.mu.Unlock()
	if info.State == Exiting && l.d.OnConn != nil {
		l.d.OnConn(info)
	}
	if l.d.OnEvent != nil {
		l.d.OnEvent(Event{Event: ev, Ref: info.Ref})
	}
}

func (l *Link) infoLocked() ConnInfo {
	i := ConnInfo{Ref: l.ref, State: l.state, SinceMs: l.d.Now().Sub(l.since).Milliseconds()}
	if l.state == Disconnected && l.d.BgExists != nil {
		alive := l.d.BgExists()
		i.Stopping = alive
		i.CanStart = !alive && l.d.Now().Sub(l.since) >= 10*time.Second
	}
	return i
}

// Info returns the current connection snapshot.
func (l *Link) Info() ConnInfo {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.infoLocked()
}

// Call uses the current connection for in-process callers only.
func (l *Link) Call(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, *ipc.Error) {
	return l.CallFor(ctx, method, params, l.Info().Ref)
}

// CallFor requires the identity captured by the page, before any Wails
// dispatch delay. A retired connection can neither send nor return a result
// on behalf of its replacement, even when application revisions coincide.
func (l *Link) CallFor(ctx context.Context, method string, params json.RawMessage, ref Ref) (json.RawMessage, *ipc.Error) {
	if !PageMethods[method] {
		return nil, ipc.E(ipc.CodeBadRequest, false)
	}
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	return l.call(ctx, method, params, ref)
}

// Picked asks the user for a file through pick, a dialog of the window
// process, and starts the data job on it. Nothing picked, by pick returning "",
// is neither a result nor an error. The connection is checked before the dialog
// opens, and the job is not sent over one that replaced it meanwhile.
func (l *Link) Picked(ctx context.Context, method string, params map[string]string, ref Ref, pick func() string) (json.RawMessage, *ipc.Error) {
	if !pickedMethods[method] {
		return nil, ipc.E(ipc.CodeBadRequest, false)
	}
	if _, e := l.CallFor(ctx, "data.status", nil, ref); e != nil {
		return nil, e
	}
	path := pick()
	if path == "" {
		return nil, nil
	}
	q := map[string]string{"path": path}
	for k, v := range params {
		if k != "path" {
			q[k] = v
		}
	}
	return l.call(ctx, method, q, ref)
}

func (l *Link) call(ctx context.Context, method string, params any, ref Ref) (json.RawMessage, *ipc.Error) {
	l.mu.Lock()
	c := l.c
	ok := c != nil && !l.closed && l.state == Connected && ref == l.ref
	l.mu.Unlock()
	if !ok {
		return nil, errNoConn
	}
	raw, err := c.Call(ctx, method, params)
	l.mu.Lock()
	defer l.mu.Unlock()
	if c != l.c || l.state != Connected || l.closed {
		return nil, errNoConn
	}
	return raw, err
}

// Status sends ui.status (WebView2 state) with a 1 s limit.
func (l *Link) Status(webview2 string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _ = l.call(ctx, "ui.status", map[string]string{"webview2": webview2}, l.Info().Ref)
}

// Leaving says that this window process ends by its own choice, and the last
// of the background's requests it has seen: what came later is for the next.
func (l *Link) Leaving(ask uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _ = l.call(ctx, "ui.leaving", map[string]uint64{"ask": ask}, l.Info().Ref)
}

// Close ends the link. A simultaneous handshake must close its own client.
func (l *Link) Close() {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.closed = true
	close(l.done)
	c := l.c
	l.c = nil
	if l.state != Exiting {
		l.state, l.since = Disconnected, l.d.Now()
	}
	l.mu.Unlock()
	if c != nil {
		c.Close()
	}
}

// Only a closed client ends a live connection. Retry interrupts backoff,
// never a connected pipe or a handshake.
func (l *Link) loop() {
	for {
		l.mu.Lock()
		c := l.c
		l.mu.Unlock()
		if c == nil {
			return
		}
		<-c.Done()
		l.mu.Lock()
		if l.closed || l.c != c || l.state == Exiting {
			l.mu.Unlock()
			return
		}
		l.c = nil
		l.state, l.since = Disconnected, l.d.Now()
		info := l.infoLocked()
		l.mu.Unlock()
		if l.d.OnConn != nil {
			l.d.OnConn(info)
		}

		for i := 0; ; i++ {
			select {
			case <-time.After(l.d.Backoff[min(i, len(l.d.Backoff)-1)]):
			case <-l.wake:
			case <-l.done:
				return
			}
			err := l.connect(time.Second, false)
			if err == nil {
				break
			}
			l.mu.Lock()
			if l.closed {
				l.mu.Unlock()
				return
			}
			var bye *ipc.ErrBye
			if errors.As(err, &bye) && bye.Code == "build_mismatch" && l.state != Mismatch {
				l.state, l.since = Mismatch, l.d.Now()
			}
			info = l.infoLocked()
			l.mu.Unlock()
			if l.d.OnConn != nil {
				l.d.OnConn(info)
			}
		}
	}
}

func (l *Link) Retry() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed && l.c == nil && l.state != Exiting {
		select {
		case l.wake <- struct{}{}:
		default:
		}
	}
}
