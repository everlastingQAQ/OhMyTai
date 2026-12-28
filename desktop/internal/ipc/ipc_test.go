package ipc

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type echo struct {
	block   chan struct{}
	entered chan struct{}
	calls   atomic.Int32
}

func (h *echo) Call(ctx context.Context, c *ServerConn, m string, p json.RawMessage) (any, *Error) {
	h.calls.Add(1)
	switch m {
	case "echo":
		return json.RawMessage(p), nil
	case "slow":
		if h.entered != nil {
			h.entered <- struct{}{}
		}
		select {
		case <-h.block:
		case <-ctx.Done():
			return nil, E(CodeTimeout, true)
		}
		return "late", nil
	case "fail":
		return nil, &Error{Code: CodeStorage, Retry: true}
	case "big":
		return strings.Repeat("x", 5000), nil
	}
	return nil, E(CodeBadRequest, false)
}

func serve(t *testing.T, kind string, lim Limits, h Handler) (*MemListener, *Server) {
	t.Helper()
	l := NewMemListener()
	s := &Server{Kind: kind, Build: "b1", Epoch: "e1", Limits: lim, Handler: h}
	go s.Serve(l)
	t.Cleanup(func() { l.Close() })
	return l, s
}

func rawFrame(b []byte) []byte {
	out := make([]byte, 4+len(b))
	binary.LittleEndian.PutUint32(out, uint32(len(b)))
	copy(out[4:], b)
	return out
}

// readAll returns what the server sent before closing.
func readAll(c Conn) []byte {
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	b, _ := io.ReadAll(c)
	return b
}

func hello(role, build string) []byte {
	b, _ := json.Marshal(Hello{T: "hello", Magic: Magic, Proto: protoRange{1, 1}, Role: role, Build: build})
	return b
}

// T-I1: malformed frames end the connection with zero bytes; the server
// keeps serving the next client.
func TestZeroByteDisconnect(t *testing.T) {
	l, _ := serve(t, PipeUI, UILimits(), &echo{})
	cases := map[string][]byte{
		"zero length": {0, 0, 0, 0},
		"oversize":    {0xff, 0xff, 0xff, 0x7f},
		"half frame":  {10, 0, 0, 0, '{'},
		"bad json":    rawFrame([]byte("{nope")),
		"array root":  rawFrame([]byte(`[{"t":"hello"}]`)),
		"unknown t":   rawFrame([]byte(`{"t":"wat"}`)),
		"bad magic":   rawFrame([]byte(`{"t":"hello","magic":"x","proto":{"min":1,"max":1},"role":"ui","build":"b1"}`)),
	}
	for name, in := range cases {
		c, _ := l.Dial()
		go c.Write(in)
		got := readAllShort(c, 2500*time.Millisecond)
		if len(got) != 0 {
			t.Errorf("%s: server sent %q", name, got)
		}
		c.Close()
	}
	// after a valid hello, an unknown frame type is also a silent close
	c, _ := l.Dial()
	cl := mustDial(t, c, RoleUI, "b1")
	cl.send(map[string]any{"t": "wat"})
	select {
	case <-cl.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("not closed")
	}
	// the server still serves
	c2, _ := l.Dial()
	cl2 := mustDial(t, c2, RoleUI, "b1")
	if r, e := cl2.Call(context.Background(), "echo", map[string]int{"a": 1}); e != nil || string(r) != `{"a":1}` {
		t.Fatal(string(r), e)
	}
}

func readAllShort(c Conn, d time.Duration) []byte {
	c.SetReadDeadline(time.Now().Add(d))
	var out []byte
	buf := make([]byte, 256)
	for {
		n, err := c.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil {
			return out
		}
	}
}

func mustDial(t *testing.T, c Conn, role, build string) *Client {
	t.Helper()
	cl, err := Dial(c, role, build, 16<<20, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl
}

// T-I3: handshake outcomes.
func TestHandshake(t *testing.T) {
	l, _ := serve(t, PipeUI, UILimits(), &echo{})
	check := func(name string, payload []byte, wantBye string) {
		c, _ := l.Dial()
		c.Write(rawFrame(payload))
		got := readAllShort(c, 2500*time.Millisecond)
		c.Close()
		if wantBye == "" {
			if len(got) != 0 {
				t.Errorf("%s: %q", name, got)
			}
			return
		}
		if !strings.Contains(string(got), `"code":"`+wantBye+`"`) {
			t.Errorf("%s: %q", name, got)
		}
	}
	check("missing magic", []byte(`{"t":"hello","proto":{"min":1,"max":1},"role":"ui","build":"b1"}`), "")
	check("proto", []byte(`{"t":"hello","magic":"OhMyTai-IPC","proto":{"min":2,"max":3},"role":"ui","build":"b1"}`), "proto_unsupported")
	check("build", hello(RoleUI, "other"), "build_mismatch")
	check("wrong pipe", hello(RoleActivate, "b1"), "wrong_pipe")
	// no hello within 2 s: zero bytes
	c, _ := l.Dial()
	t0 := time.Now()
	if got := readAllShort(c, 4*time.Second); len(got) != 0 || time.Since(t0) > 3*time.Second {
		t.Fatalf("idle: %q after %v", got, time.Since(t0))
	}
	c.Close()
	// a bye reaches the client as ErrBye
	c, _ = l.Dial()
	_, err := Dial(c, RoleUI, "nope", 1<<20, nil)
	var bye *ErrBye
	if !errors.As(err, &bye) || bye.Code != "build_mismatch" {
		t.Fatal(err)
	}
	// Admit can refuse a second ui
	l2 := NewMemListener()
	s2 := &Server{Kind: PipeUI, Build: "b1", Limits: UILimits(), Handler: &echo{}, Admit: func(*ServerConn) string { return "ui_exists" }}
	go s2.Serve(l2)
	defer l2.Close()
	c, _ = l2.Dial()
	_, err = Dial(c, RoleUI, "b1", 1<<20, nil)
	if !errors.As(err, &bye) || bye.Code != "ui_exists" {
		t.Fatal(err)
	}
}

// T-I5: a canceled request is never answered; the handler sees ctx done.
func TestCancel(t *testing.T) {
	h := &echo{block: make(chan struct{}), entered: make(chan struct{}, 1)}
	l, _ := serve(t, PipeUI, UILimits(), h)
	c, _ := l.Dial()
	cl := mustDial(t, c, RoleUI, "b1")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan *Error, 1)
	go func() { _, e := cl.Call(ctx, "slow", nil); done <- e }()
	<-h.entered
	cancel()
	if e := <-done; e == nil || e.Code != CodeCanceled {
		t.Fatal(e)
	}
	// the next call works and the canceled id produced no stray response
	if r, e := cl.Call(context.Background(), "echo", 7); e != nil || string(r) != "7" {
		t.Fatal(string(r), e)
	}
	// deadlineMs bounds the handler
	ctx2, c2 := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer c2()
	if _, e := cl.Call(ctx2, "slow", nil); e == nil || e.Code != CodeTimeout {
		t.Fatal(e)
	}
}

// T-I9 (transport part): errors carry only code, retry and named extras.
func TestErrorShape(t *testing.T) {
	l, _ := serve(t, PipeUI, UILimits(), &echo{})
	c, _ := l.Dial()
	cl := mustDial(t, c, RoleUI, "b1")
	_, e := cl.Call(context.Background(), "fail", nil)
	b, _ := json.Marshal(e)
	if string(b) != `{"code":"storage","retry":true}` {
		t.Fatal(string(b))
	}
	_, e = cl.Call(context.Background(), "nosuch", "secret-path-C:\\x")
	b, _ = json.Marshal(e)
	if strings.Contains(string(b), "secret") || e.Code != CodeBadRequest {
		t.Fatal(string(b))
	}
}

// T-I10: -ctl limits.
func TestCtlLimits(t *testing.T) {
	lim := CtlLimits()
	l, _ := serve(t, PipeCtl, lim, &echo{})
	// connected, silent: closed within 2 s with zero bytes
	c, _ := l.Dial()
	t0 := time.Now()
	if got := readAllShort(c, 4*time.Second); len(got) != 0 || time.Since(t0) > 2500*time.Millisecond {
		t.Fatal(got, time.Since(t0))
	}
	// third request closes the connection
	c, _ = l.Dial()
	cl := mustDial(t, c, RoleActivate, "b1")
	for i := 0; i < 2; i++ {
		if _, e := cl.Call(context.Background(), "echo", i); e != nil {
			t.Fatal(i, e)
		}
	}
	if _, e := cl.Call(context.Background(), "echo", 3); e == nil || e.Code != CodeDisconnected {
		t.Fatal("third request answered", e)
	}
	// more than 16 KiB inbound (in frames under 4 KiB) closes
	c, _ = l.Dial()
	c.Write(rawFrame(hello(RoleActivate, "b1")))
	readFrame(c, 1<<20) // welcome
	pad := strings.Repeat("y", 3900)
	go func(c Conn) {
		for i := 0; i < 6; i++ {
			if _, err := c.Write(rawFrame([]byte(fmt.Sprintf(`{"t":"cancel","id":%d,"pad":"%s"}`, i+1, pad)))); err != nil {
				return
			}
		}
	}(c)
	if got := readAllShort(c, 3*time.Second); len(got) != 0 {
		t.Fatalf("answered %q", got)
	}
	// a frame over 4 KiB closes
	c, _ = l.Dial()
	c.Write(rawFrame(hello(RoleActivate, "b1")))
	readFrame(c, 1<<20)
	go c.Write(rawFrame([]byte(`{"t":"req","id":1,"m":"echo","p":"` + strings.Repeat("z", 5000) + `"}`)))
	if got := readAllShort(c, 3*time.Second); len(got) != 0 {
		t.Fatal("oversize frame answered")
	}
	// a response over 4 KiB becomes too_large
	c, _ = l.Dial()
	cl = mustDial(t, c, RoleActivate, "b1")
	if _, e := cl.Call(context.Background(), "big", nil); e == nil || e.Code != CodeTooLarge {
		t.Fatal(e)
	}
	cl.Close()
	// a normal activation still works afterwards
	c, _ = l.Dial()
	cl = mustDial(t, c, RoleActivate, "b1")
	if _, e := cl.Call(context.Background(), "echo", 1); e != nil {
		t.Fatal(e)
	}
	cl.Close()
	// the whole connection is limited to 5 s
	c, _ = l.Dial()
	cl = mustDial(t, c, RoleActivate, "b1")
	select {
	case <-cl.Done():
	case <-time.After(7 * time.Second):
		t.Fatal("ctl connection outlived 5 s")
	}
}

// T-I7: a client that stops reading keeps server memory bounded (coalesced
// dates <= 31, then resync) and is disconnected after the write timeout.
func TestBackpressure(t *testing.T) {
	lim := UILimits()
	if lim.WriteTimeout != 5*time.Second {
		t.Fatal("changed write deadline")
	}
	attached := make(chan *ServerConn, 1)
	l := NewMemListener()
	s := &Server{Kind: PipeUI, Build: "b1", Limits: lim, Handler: &echo{}, Attach: func(c *ServerConn) { attached <- c }}
	go s.Serve(l)
	defer l.Close()
	c, _ := l.Dial()
	c.Write(rawFrame(hello(RoleUI, "b1")))
	readFrame(c, 1<<20)
	defer c.Close()
	sc := <-attached
	start := time.Now()
	for i := 0; i < 1000; i++ {
		sc.PushDay(uint64(i), 1, 1, []string{fmt.Sprintf("2026-%02d-%02d", 1+i%12, 1+i%28)})
		if n := sc.PendingDates(); n > MaxDates {
			t.Fatalf("pending dates %d", n)
		}
	}
	// not reading: the writer is stuck on its first frame and gives up
	select {
	case <-sc.Context().Done():
	case <-time.After(lim.WriteTimeout + 2*time.Second):
		t.Fatal("stalled reader not disconnected")
	}
	elapsed := time.Since(start)
	if elapsed < lim.WriteTimeout-100*time.Millisecond {
		t.Fatal("premature disconnect", elapsed)
	}
	next, err := l.Dial()
	if err != nil {
		t.Fatal(err)
	}
	client := mustDial(t, next, RoleUI, "b1")
	if b, e := client.Call(context.Background(), "echo", 1); e != nil || string(b) != "1" {
		t.Fatal("pipe not reusable", e)
	}
	t.Logf("1000 events, pending dates <= %d, disconnected in %v, next handshake usable", MaxDates, elapsed)
}

// Events are coalesced and ordered: exiting, resync, zone, status, day, focus.
func TestEventOrderAndCoalescing(t *testing.T) {
	attached := make(chan *ServerConn, 1)
	l := NewMemListener()
	s := &Server{Kind: PipeUI, Build: "b1", Limits: UILimits(), Handler: &echo{}, Attach: func(c *ServerConn) { attached <- c }}
	go s.Serve(l)
	defer l.Close()
	c, _ := l.Dial()
	defer c.Close()
	c.Write(rawFrame(hello(RoleUI, "b1")))
	if _, err := readFrame(c, 1<<20); err != nil {
		t.Fatal(err)
	}
	sc := <-attached
	// An unread net.Pipe response holds the writer without preventing
	// event producers from taking the queue lock. Drain it after each
	// series of pushes to check the exact order without scheduling races.
	queue := func(id uint64) {
		f, _ := encode(request{T: "req", ID: id, M: "echo", P: id}, 0)
		if _, err := c.Write(f); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(time.Second)
		for {
			sc.mu.Lock()
			writing := sc.writing
			sc.mu.Unlock()
			if writing == id {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("reply not writing")
			}
			time.Sleep(time.Millisecond)
		}
	}
	var seq uint64
	check := func(id uint64, names ...string) {
		c.SetReadDeadline(time.Now().Add(2 * time.Second))
		b, err := readFrame(c, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		r, err := parse(b)
		if err != nil || r.ID == nil || *r.ID != id || r.T != "res" {
			t.Fatal(string(b))
		}
		for _, name := range names {
			b, err = readFrame(c, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			seq++
			var ev Event
			if json.Unmarshal(b, &ev) != nil || ev.Seq != seq || ev.N != name {
				t.Fatal(name, string(b))
			}
			if name == "day.changed" && string(ev.P) != `{"dataRev":7,"storeGen":1,"zoneRev":3,"dates":["2026-12-01","2026-12-02"]}` {
				t.Fatal(string(ev.P))
			}
		}
	}
	queue(1)
	sc.PushFocus(1)
	sc.PushDay(5, 1, 3, []string{"2026-12-01"})
	sc.PushDay(7, 1, 3, []string{"2026-12-02", "2026-12-01"})
	sc.PushStatus(map[string]int{"statusRev": 9})
	sc.PushZone(map[string]int{"zoneRev": 3})
	check(1, "zone.changed", "status.changed", "day.changed", "ui.focus")

	queue(2)
	sc.PushDay(8, 1, 3, []string{"2026-12-03"})
	sc.PushDay(9, 1, 4, []string{"2026-12-03"})
	sc.PushExiting()
	sc.PushFocus(1)
	check(2, "app.exiting", "resync", "ui.focus")
	c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if b, err := readFrame(c, 1<<20); err == nil {
		t.Fatal("extra frame after resync", string(b))
	}
}
