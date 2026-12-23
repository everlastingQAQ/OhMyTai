package ipc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"
)

// ErrBye carries the server's bye code.
type ErrBye struct{ Code string }

func (e *ErrBye) Error() string { return "ipc: bye " + e.Code }

var ErrHandshake = errors.New("ipc: handshake failed")

// Client is one connection from the ui process or an activator.
type Client struct {
	conn    Conn
	Welcome Welcome
	maxIn   int

	mu      sync.Mutex
	nextID  uint64
	waiting map[uint64]chan response2
	closed  bool
	done    chan struct{}
	onEvent func(Event)
	wmu     sync.Mutex
}

type response2 struct {
	r json.RawMessage
	e *Error
}

// Dial performs the handshake on an already connected Conn.
func Dial(conn Conn, role, build string, maxIn int, onEvent func(Event)) (*Client, error) {
	var id [8]byte
	_, _ = rand.Read(id[:])
	h := Hello{T: "hello", Magic: Magic, Proto: protoRange{Min: ProtoVersion, Max: ProtoVersion}, Role: role, Build: build, Client: hex.EncodeToString(id[:])}
	f, err := encode(h, 0)
	if err != nil {
		return nil, err
	}
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write(f); err != nil {
		conn.Close()
		return nil, ErrHandshake
	}
	_ = conn.SetWriteDeadline(time.Time{})
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	b, err := readFrame(conn, maxIn)
	if err != nil {
		conn.Close()
		return nil, ErrHandshake
	}
	_ = conn.SetReadDeadline(time.Time{})
	e, err := parse(b)
	if err != nil {
		conn.Close()
		return nil, ErrHandshake
	}
	if e.T == "bye" {
		conn.Close()
		return nil, &ErrBye{Code: e.Code}
	}
	var w Welcome
	if e.T != "welcome" || json.Unmarshal(b, &w) != nil || w.Build != build || w.Proto != ProtoVersion {
		conn.Close()
		return nil, ErrHandshake
	}
	c := &Client{conn: conn, Welcome: w, maxIn: maxIn, waiting: map[uint64]chan response2{}, done: make(chan struct{}), onEvent: onEvent}
	go c.reader()
	return c, nil
}

// Done is closed when the connection ends.
func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) reader() {
	defer c.shut()
	for {
		b, err := readFrame(c.conn, c.maxIn)
		if err != nil {
			return
		}
		e, err := parse(b)
		if err != nil {
			return
		}
		switch e.T {
		case "res":
			if e.ID == nil {
				return
			}
			c.mu.Lock()
			ch, ok := c.waiting[*e.ID]
			delete(c.waiting, *e.ID)
			c.mu.Unlock()
			if !ok {
				continue // unknown or canceled id: drop
			}
			if e.OK != nil && *e.OK {
				ch <- response2{r: e.R}
			} else {
				er := e.E
				if er == nil {
					er = E(CodeInternal, false)
				}
				ch <- response2{e: er}
			}
		case "evt":
			if c.onEvent != nil {
				c.onEvent(Event{T: "evt", Seq: e.Seq, N: e.N, P: e.P})
			}
		default:
			return
		}
	}
}

// Call sends a request and waits for its response, ctx or disconnect. A
// canceled ctx sends cancel{id}; a late response is dropped.
func (c *Client) Call(ctx context.Context, m string, p any) (json.RawMessage, *Error) {
	if p == nil {
		p = struct{}{}
	}
	ch := make(chan response2, 1)
	id, e := c.request(ctx, m, p, ch)
	if e != nil {
		return nil, e
	}
	select {
	case r := <-ch:
		return r.r, r.e
	case <-ctx.Done():
		if c.forget(id) {
			_ = c.send(cancelMsg{T: "cancel", ID: id})
		}
		return nil, canceled(ctx)
	case <-c.done:
		return nil, E(CodeDisconnected, true)
	}
}

// Allocate and transmit under the same write lock. Concurrent callers must
// arrive in increasing id order, and a request canceled in line is never sent.
func (c *Client) request(ctx context.Context, m string, p any, ch chan response2) (uint64, *Error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if ctx.Err() != nil {
		return 0, canceled(ctx)
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return 0, E(CodeDisconnected, true)
	}
	if max := c.Welcome.Limits["maxInflight"]; max > 0 && len(c.waiting) >= max {
		c.mu.Unlock()
		return 0, E(CodeBusy, true)
	}
	c.nextID++
	id := c.nextID
	c.waiting[id] = ch
	c.mu.Unlock()
	var dl int64
	deadline, _ := ctx.Deadline()
	if !deadline.IsZero() {
		dl = max(int64(time.Until(deadline)/time.Millisecond), 1)
	}
	f, err := encode(request{T: "req", ID: id, M: m, P: p, DeadlineMs: dl}, 64<<10)
	if err != nil || ctx.Err() != nil {
		c.forget(id)
		if ctx.Err() != nil {
			return 0, canceled(ctx)
		}
		if errors.Is(err, errTooLarge) {
			return 0, E(CodeTooLarge, false)
		}
		return 0, E(CodeBadRequest, false)
	}
	if c.write(f, deadline) != nil {
		c.forget(id)
		return 0, E(CodeDisconnected, true)
	}
	return id, nil
}

func canceled(ctx context.Context) *Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return E(CodeTimeout, true)
	}
	return E(CodeCanceled, false)
}

func (c *Client) forget(id uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.waiting[id]
	delete(c.waiting, id)
	return ok
}

func (c *Client) send(v any) error {
	f, err := encode(v, 64<<10)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.write(f, time.Time{})
}

func (c *Client) write(f []byte, deadline time.Time) error {
	_ = c.conn.SetWriteDeadline(writeBy(5*time.Second, deadline))
	n, err := c.conn.Write(f)
	if err == nil && n != len(f) {
		err = io.ErrShortWrite
	}
	if err != nil {
		c.shut()
	}
	return err
}

func (c *Client) shut() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	for id, ch := range c.waiting {
		ch <- response2{e: E(CodeDisconnected, true)}
		delete(c.waiting, id)
	}
	c.mu.Unlock()
	_ = c.conn.Close()
	close(c.done)
}

// Close ends the connection.
func (c *Client) Close() { c.shut() }
