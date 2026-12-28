package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"sync"
	"time"
)

// Handler implements the methods. It returns a JSON-encodable result or a
// fixed Error. ctx ends on cancel, disconnect or the client's deadline.
type Handler interface {
	Call(ctx context.Context, c *ServerConn, method string, params json.RawMessage) (any, *Error)
}

// Listener yields connected instances one at a time (one pipe instance).
type Listener interface {
	Accept() (Conn, error)
	Close() error
}

// Server serves one pipe kind.
type Server struct {
	Kind    string // PipeUI or PipeCtl
	Build   string
	Epoch   string
	Caps    []string
	Limits  Limits
	Handler Handler
	// Verify checks the peer's identity before any byte is read; false
	// closes the connection with zero bytes.
	Verify func(Conn) bool
	// Admit runs after a valid hello; a non-empty code is sent as bye.
	Admit func(c *ServerConn) string
	// Attach and Detach bracket a live ui connection (events).
	Attach func(c *ServerConn)
	Detach func(c *ServerConn)
}

// Serve accepts until the listener fails. Connections are handled one at a
// time because each pipe has exactly one instance.
func (s *Server) Serve(l Listener) error {
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		s.handle(c)
	}
}

// ServerConn is one accepted connection after a valid hello.
type ServerConn struct {
	s      *Server
	conn   Conn
	role   string
	ctx    context.Context
	cancel context.CancelFunc
	// PID of the peer, if the transport knows it.
	PID uint32

	mu       sync.Mutex
	closed   bool
	inflight map[uint64]context.CancelFunc
	resQ     []reply
	lastID   uint64
	busyID   uint64 // at most one overflow id, never a ninth encoded reply
	writing  uint64 // popped by the single writer, retained in inflight
	deadline time.Time
	pend     pendingEvents
	seq      uint64
	signal   chan struct{}
	wg       sync.WaitGroup
}

// PIDConn is implemented by transports that know the client PID.
type PIDConn interface{ ClientPID() uint32 }

type pendingEvents struct {
	dates     map[string]struct{}
	dataRev   uint64
	storeGen  uint64
	zoneRev   uint64
	zoneFrom  int64
	zoneUntil int64
	statusRev uint64
	hasDay    bool
	zone      json.RawMessage
	status    json.RawMessage
	resync    bool
	focus     bool
	focusAsk  uint64
	panels    []json.RawMessage
	exiting   bool
}

// MaxDates is the coalesced date set bound; beyond it a resync is sent.
const MaxDates = 31

func (s *Server) handle(conn Conn) {
	defer conn.Close()
	if s.Verify != nil && !s.Verify(conn) {
		return
	}
	lim := s.Limits
	start := time.Now()
	var connDeadline time.Time
	if lim.MaxConn > 0 {
		connDeadline = start.Add(lim.MaxConn)
	}
	hd := start.Add(lim.HelloTimeout)
	if !connDeadline.IsZero() && connDeadline.Before(hd) {
		hd = connDeadline
	}
	_ = conn.SetReadDeadline(hd)
	b, err := readFrame(conn, lim.MaxInFrame)
	if err != nil {
		return
	}
	in := len(b) + 4
	var h Hello
	if json.Unmarshal(b, &h) != nil || h.T != "hello" || h.Magic != Magic {
		return
	}
	if _, err := parse(b); err != nil {
		return
	}
	sendBye := func(code string) {
		if f, err := encode(bye{T: "bye", Code: code}, 0); err == nil {
			deadline := writeBy(lim.WriteTimeout, connDeadline)
			_ = conn.SetWriteDeadline(deadline)
			if _, err := conn.Write(f); err == nil {
				// A bye is followed by peer EOF. Give the client a bounded
				// chance to consume it before DisconnectNamedPipe discards
				// unread bytes. Never flush a server pipe synchronously.
				_ = conn.SetReadDeadline(writeBy(250*time.Millisecond, deadline))
				var ack [1]byte
				_, _ = conn.Read(ack[:])
			}
		}
	}
	if h.Proto.Min > ProtoVersion || h.Proto.Max < ProtoVersion {
		sendBye("proto_unsupported")
		return
	}
	if h.Build != s.Build {
		sendBye("build_mismatch")
		return
	}
	want := RoleUI
	if s.Kind == PipeCtl {
		want = RoleActivate
	}
	if h.Role != want {
		sendBye("wrong_pipe")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	sc := &ServerConn{s: s, conn: conn, role: h.Role, ctx: ctx, cancel: cancel, deadline: connDeadline, inflight: map[uint64]context.CancelFunc{}, signal: make(chan struct{}, 1)}
	if p, ok := conn.(PIDConn); ok {
		sc.PID = p.ClientPID()
	}
	if s.Admit != nil {
		if code := s.Admit(sc); code != "" {
			cancel()
			sendBye(code)
			return
		}
	}
	// Also release a peer whose welcome write failed after admission.
	if s.Detach != nil {
		defer s.Detach(sc)
	}
	defer cancel()
	w := Welcome{T: "welcome", Proto: ProtoVersion, Build: s.Build, Epoch: s.Epoch, Caps: s.Caps,
		Limits: map[string]int{"maxFrame": lim.MaxOutRes, "maxInflight": lim.MaxInflight}}
	f, err := encode(w, 0)
	if err != nil {
		return
	}
	_ = conn.SetWriteDeadline(writeBy(lim.WriteTimeout, connDeadline))
	if n, err := conn.Write(f); err != nil || n != len(f) {
		return
	}
	_ = conn.SetWriteDeadline(time.Time{})
	writerDone := make(chan struct{})
	go func() { defer close(writerDone); sc.writer() }()
	if s.Attach != nil {
		s.Attach(sc)
	}
	sc.reader(connDeadline, in)
	cancel() // revoke commands before notifying the UI manager
	sc.shut()
	<-writerDone
	sc.wg.Wait()
}

func writeBy(limit time.Duration, deadline time.Time) time.Time {
	end := time.Now().Add(limit)
	if !deadline.IsZero() && deadline.Before(end) {
		return deadline
	}
	return end
}

func (c *ServerConn) Role() string { return c.role }

// Context is canceled on disconnect and is never shared across connections.
func (c *ServerConn) Context() context.Context { return c.ctx }

// reader processes requests until the peer leaves or breaks a rule.
func (c *ServerConn) reader(connDeadline time.Time, in int) {
	lim := c.s.Limits
	winStart := time.Now()
	requests := 0
	for {
		_ = c.conn.SetReadDeadline(connDeadline)
		b, err := readFrame(c.conn, lim.MaxInFrame)
		if err != nil {
			return // EOF, deadline or oversize: zero-byte disconnect
		}
		if lim.Window > 0 && time.Since(winStart) >= lim.Window {
			winStart, in = time.Now(), 0
		}
		in += len(b) + 4
		if in > lim.MaxInTotal {
			return
		}
		e, err := parse(b)
		if err != nil {
			return
		}
		switch e.T {
		case "req":
			if e.ID == nil || e.M == "" {
				return
			}
			requests++
			if lim.MaxRequests > 0 && requests > lim.MaxRequests {
				return
			}
			if !c.startCall(*e.ID, e.M, e.P, e.DeadlineMs) {
				return
			}
		case "cancel":
			if e.ID == nil {
				return
			}
			c.cancelCall(*e.ID)
		default:
			return
		}
	}
}

type reply struct {
	id    uint64
	frame []byte
}

// An entry covers execution, encoding, the queue and the actual write. Keep
// only one overflow id to turn into busy when a slot frees up. A peer that
// continues flooding the full connection must reconnect.
func (c *ServerConn) startCall(id uint64, m string, p json.RawMessage, deadlineMs int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if id <= c.lastID || id > 1<<53-1 || c.closed || deadlineMs < 0 || deadlineMs > 1<<53-1 {
		return false
	}
	c.lastID = id
	if len(c.inflight) >= c.s.Limits.MaxInflight {
		if c.busyID != 0 {
			return false
		}
		c.busyID = id
		return true
	}
	var ctx context.Context
	var cancel context.CancelFunc
	if deadlineMs > 0 {
		// Every method has a shorter independent host deadline.
		ctx, cancel = context.WithTimeout(c.ctx, time.Duration(min(deadlineMs, 60000))*time.Millisecond)
	} else {
		ctx, cancel = context.WithCancel(c.ctx)
	}
	c.inflight[id] = cancel
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer cancel()
		v, e := c.s.Handler.Call(ctx, c, m, p)
		c.mu.Lock()
		if c.closed || c.inflight[id] == nil {
			c.releaseLocked(id)
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
		frame := c.encodeReply(id, v, e)
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.closed || c.inflight[id] == nil {
			c.releaseLocked(id)
			return
		}
		c.resQ = append(c.resQ, reply{id, frame})
		c.kick()
	}()
	return true
}

func (c *ServerConn) cancelCall(id uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busyID == id {
		c.busyID = 0
		return
	}
	if f := c.inflight[id]; f != nil {
		f()
		c.inflight[id] = nil
		for i, r := range c.resQ {
			if r.id == id {
				c.resQ = slices.Delete(c.resQ, i, i+1)
				c.releaseLocked(id)
				return
			}
		}
		// The running callback or writer releases its own slot. A frame
		// already handed to the transport cannot be withdrawn.
	}
}

func (c *ServerConn) releaseLocked(id uint64) {
	delete(c.inflight, id)
	if overflow := c.busyID; overflow != 0 && !c.closed {
		c.busyID = 0
		c.inflight[overflow] = func() {}
		c.resQ = append(c.resQ, reply{overflow, c.encodeReply(overflow, nil, E(CodeBusy, true))})
		c.kick()
	}
}

func (c *ServerConn) encodeReply(id uint64, v any, e *Error) []byte {
	r := response{T: "res", ID: id, OK: e == nil, R: v, E: e}
	if e != nil {
		r.R = nil
	}
	f, err := encode(r, c.s.Limits.MaxOutRes)
	if errors.Is(err, errTooLarge) {
		f, err = encode(response{T: "res", ID: id, OK: false, E: E(CodeTooLarge, false)}, 0)
	}
	if err != nil {
		f, _ = encode(response{T: "res", ID: id, OK: false, E: E(CodeInternal, false)}, 0)
	}
	return f
}

func (c *ServerConn) kick() {
	select {
	case c.signal <- struct{}{}:
	default:
	}
}

func (p *pendingEvents) invalidate() {
	p.resync, p.hasDay, p.dates, p.dataRev = true, false, nil, 0
}

// Keep generation and zone high-water marks after delivery. No dates,
// snapshots or data revisions from an older generation may cross a switch.
func (p *pendingEvents) advance(store, zone uint64) bool {
	if store != 0 && store < p.storeGen || zone != 0 && zone < p.zoneRev {
		return false
	}
	if store > p.storeGen {
		if p.storeGen != 0 {
			p.invalidate()
			p.status = nil
		}
		p.storeGen = store
	}
	if zone > p.zoneRev {
		if p.zoneRev != 0 {
			p.invalidate()
			p.zone = nil
		}
		p.zoneRev, p.zoneFrom, p.zoneUntil = zone, 0, 0
	}
	return true
}

func (c *ServerConn) PushDay(dataRev, storeGen, zoneRev uint64, dates []string) {
	c.pushRaw(func(p *pendingEvents) {
		if storeGen == 0 || zoneRev == 0 || !p.advance(storeGen, zoneRev) || p.resync {
			return
		}
		if p.dates == nil {
			p.dates = map[string]struct{}{}
		}
		for _, date := range dates {
			p.dates[date] = struct{}{}
			if len(p.dates) > MaxDates {
				p.invalidate()
				return
			}
		}
		p.hasDay = true
		p.dataRev = max(p.dataRev, dataRev)
	})
}

func (c *ServerConn) pushRaw(set func(p *pendingEvents)) {
	c.mu.Lock()
	if !c.closed {
		set(&c.pend)
	}
	c.mu.Unlock()
	c.kick()
}

func (c *ServerConn) PushZone(v any) {
	b, err := json.Marshal(v)
	var stamp struct {
		ZoneRev    uint64
		ValidFrom  int64
		ValidUntil int64
	}
	if err != nil || json.Unmarshal(b, &stamp) != nil {
		return
	}
	c.pushRaw(func(p *pendingEvents) {
		if !p.advance(0, stamp.ZoneRev) {
			return
		}
		// A backwards clock jump can move both ends of the new window
		// earlier. Prefer current coverage, then the later expiration.
		now := time.Now().Unix()
		oldLive := p.zoneFrom <= now && now < p.zoneUntil
		newLive := stamp.ValidFrom <= now && now < stamp.ValidUntil
		if p.zoneFrom < p.zoneUntil && ((oldLive && !newLive) ||
			(oldLive == newLive && stamp.ValidUntil < p.zoneUntil)) {
			return
		}
		p.zone, p.zoneFrom, p.zoneUntil = b, stamp.ValidFrom, stamp.ValidUntil
	})
}
func (c *ServerConn) PushStatus(v any) {
	b, err := json.Marshal(v)
	var stamp struct{ StatusRev, StoreGen uint64 }
	if err != nil || json.Unmarshal(b, &stamp) != nil {
		return
	}
	c.pushRaw(func(p *pendingEvents) {
		if stamp.StatusRev <= p.statusRev || !p.advance(stamp.StoreGen, 0) {
			return
		}
		p.status, p.statusRev = b, stamp.StatusRev
	})
}
func (c *ServerConn) PushResync() {
	c.pushRaw((*pendingEvents).invalidate)
}
func (c *ServerConn) PushExiting() { c.pushRaw(func(p *pendingEvents) { p.exiting = true }) }

// maxPanels bounds what waits for a window that does not read.
const maxPanels = 4

type focusAsk struct {
	Ask uint64 `json:"ask"`
}

// PushFocus asks the window to come forward. ask numbers the request among
// those for the panel, so that a leaving window can say what it has seen.
func (c *ServerConn) PushFocus(ask uint64) {
	c.pushRaw(func(p *pendingEvents) { p.focus, p.focusAsk = true, max(p.focusAsk, ask) })
}

// PushPanel passes one request for the panel on as it is. Unlike the others
// these do not merge: a second click means something else than the first.
func (c *ServerConn) PushPanel(v json.RawMessage) {
	c.pushRaw(func(p *pendingEvents) {
		if len(p.panels) == maxPanels {
			p.panels = p.panels[1:]
		}
		p.panels = append(p.panels, v)
	})
}

// PendingDates is for tests: the coalesced date count.
func (c *ServerConn) PendingDates() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pend.dates)
}

type dayChanged struct {
	DataRev  uint64   `json:"dataRev"`
	StoreGen uint64   `json:"storeGen"`
	ZoneRev  uint64   `json:"zoneRev"`
	Dates    []string `json:"dates"`
}

// writer sends responses first, then events in the order exiting, resync,
// zone, status, day, focus (02-ipc §8). A write that does not finish in
// WriteTimeout ends the connection.
func (c *ServerConn) writer() {
	for {
		select {
		case <-c.signal:
		case <-c.ctx.Done():
			return
		}
		for {
			f, ok := c.next()
			if !ok {
				break
			}
			_ = c.conn.SetWriteDeadline(writeBy(c.s.Limits.WriteTimeout, c.deadline))
			if n, err := c.conn.Write(f); err != nil || n != len(f) {
				c.shut()
				return
			}
			c.mu.Lock()
			if c.writing != 0 {
				c.releaseLocked(c.writing)
				c.writing = 0
			}
			c.mu.Unlock()
		}
	}
}

func (c *ServerConn) next() ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, false
	}
	if len(c.resQ) > 0 {
		r := c.resQ[0]
		c.resQ[0] = reply{}
		c.resQ = c.resQ[1:]
		c.writing = r.id
		return r.frame, true
	}
	p := &c.pend
	evt := func(n string, payload any) ([]byte, bool) {
		c.seq++
		raw, _ := json.Marshal(payload)
		f, err := encode(Event{T: "evt", Seq: c.seq, N: n, P: raw}, c.s.Limits.MaxOutEvt)
		if err != nil {
			p.resync = true
			f, _ = encode(Event{T: "evt", Seq: c.seq, N: "resync", P: json.RawMessage(`{"reason":"overflow"}`)}, 0)
			p.resync = false
		}
		return f, true
	}
	switch {
	case p.exiting:
		p.exiting = false
		return evt("app.exiting", struct{}{})
	case p.resync:
		p.resync = false
		return evt("resync", map[string]string{"reason": "overflow"})
	case p.zone != nil:
		z := p.zone
		p.zone = nil
		return evt("zone.changed", z)
	case p.status != nil:
		s := p.status
		p.status = nil
		return evt("status.changed", s)
	case p.hasDay:
		dates := make([]string, 0, len(p.dates))
		for d := range p.dates {
			dates = append(dates, d)
		}
		sort.Strings(dates)
		d := dayChanged{DataRev: p.dataRev, StoreGen: p.storeGen, ZoneRev: p.zoneRev, Dates: dates}
		p.hasDay, p.dates, p.dataRev = false, nil, 0
		return evt("day.changed", d)
	case p.focus:
		p.focus = false
		return evt("ui.focus", focusAsk{p.focusAsk})
	case len(p.panels) > 0:
		v := p.panels[0]
		p.panels = p.panels[1:]
		return evt("ui.panel", v)
	}
	return nil, false
}

// shut closes the connection once and cancels its calls.
func (c *ServerConn) shut() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.resQ = nil
	c.busyID = 0
	for _, f := range c.inflight {
		if f != nil {
			f()
		}
	}
	clear(c.inflight)
	c.mu.Unlock()
	c.cancel()
	_ = c.conn.Close()
}

// Close ends the connection from the server side.
func (c *ServerConn) Close() { c.shut() }
