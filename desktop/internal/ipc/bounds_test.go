package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"
)

type encodingBarrier struct{ entered, release chan struct{} }

func (b encodingBarrier) MarshalJSON() ([]byte, error) {
	b.entered <- struct{}{}
	<-b.release
	return []byte("true"), nil
}
func (b encodingBarrier) Call(context.Context, *ServerConn, string, json.RawMessage) (any, *Error) {
	return b, nil
}

func testConn(h Handler) *ServerConn {
	return &ServerConn{s: &Server{Kind: PipeUI, Limits: UILimits(), Handler: h}, ctx: context.Background(),
		inflight: map[uint64]context.CancelFunc{}, signal: make(chan struct{}, 1)}
}

func TestReplyLimitThroughEncodingAndCancellation(t *testing.T) {
	barrier := encodingBarrier{make(chan struct{}), make(chan struct{})}
	c := testConn(barrier)
	max := uint64(c.s.Limits.MaxInflight)
	for id := uint64(1); id <= max; id++ {
		if !c.startCall(id, "encode", nil, 0) {
			t.Fatal(id)
		}
		<-barrier.entered
	}
	if !c.startCall(max+1, "busy", nil, 0) || c.startCall(max+2, "excess", nil, 0) {
		t.Fatal("overflow not bounded")
	}
	if len(c.inflight) != int(max) || len(c.resQ) != 0 {
		t.Fatal("encoding escaped response budget")
	}
	c.cancelCall(1)
	c.cancelCall(1)
	close(barrier.release)
	c.wg.Wait()
	if len(c.inflight) != int(max) || len(c.resQ) != int(max) {
		t.Fatal(len(c.inflight), len(c.resQ))
	}
	c.cancelCall(2)
	c.cancelCall(2)
	if len(c.inflight) != int(max)-1 || len(c.resQ) != int(max)-1 {
		t.Fatal("queued cancellation not retired")
	}
	busy := false
	for _, r := range c.resQ {
		if r.id == 1 || r.id == 2 {
			t.Fatal("answered canceled id")
		}
		if r.id == max+1 {
			busy = bytes.Contains(r.frame, []byte(`"code":"busy"`))
		}
	}
	if !busy || c.startCall(1, "duplicate", nil, 0) {
		t.Fatal("busy or replay handling")
	}
	t.Logf("encoding limit=%d, two idempotent cancellations, one busy; queued=%d", max, len(c.resQ))
}

func TestWritingReplyStillConsumesSlot(t *testing.T) {
	l := NewMemListener()
	defer l.Close()
	attached := make(chan *ServerConn, 1)
	lim := UILimits()
	lim.WriteTimeout = 2 * time.Second
	s := &Server{Kind: PipeUI, Build: "b1", Limits: lim, Handler: &echo{}, Attach: func(c *ServerConn) { attached <- c }}
	go s.Serve(l)
	conn, err := l.Dial()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write(rawFrame(hello(RoleUI, "b1"))); err != nil {
		t.Fatal(err)
	}
	if _, err := readFrame(conn, 1<<20); err != nil {
		t.Fatal(err)
	}
	sc := <-attached
	max := uint64(lim.MaxInflight)
	for id := uint64(1); id <= max+1; id++ {
		f, _ := encode(request{T: "req", ID: id, M: "echo", P: id}, 0)
		if _, err := conn.Write(f); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(time.Second)
	for {
		sc.mu.Lock()
		queued, total, writing, busy := len(sc.resQ), len(sc.inflight), sc.writing, sc.busyID
		sc.mu.Unlock()
		if queued == int(max)-1 && total == int(max) && writing != 0 && busy == max+1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(queued, total, writing, busy)
		}
		time.Sleep(time.Millisecond)
	}
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	seen := map[uint64]bool{}
	for range max + 1 {
		b, err := readFrame(conn, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		e, err := parse(b)
		if err != nil || e.ID == nil || seen[*e.ID] {
			t.Fatal(err)
		}
		seen[*e.ID] = true
		if *e.ID == max+1 && (e.E == nil || e.E.Code != CodeBusy) {
			t.Fatal(e.E)
		}
	}
	t.Logf("one real blocked frame, %d queued, one overflow id, %d distinct replies after drain", max-1, len(seen))
}

func TestEventHighWaterAndReset(t *testing.T) {
	c := testConn(&echo{})
	c.PushStatus(map[string]int{"statusRev": 8, "storeGen": 1})
	c.PushStatus(map[string]int{"statusRev": 7, "storeGen": 1})
	c.PushZone(map[string]int{"zoneRev": 1, "validUntil": 18})
	c.PushZone(map[string]int{"zoneRev": 1, "validUntil": 36})
	c.PushZone(map[string]int{"zoneRev": 1, "validUntil": 19})
	c.PushDay(77, 1, 1, []string{"a"})
	if !bytes.Contains(c.pend.status, []byte(`"statusRev":8`)) || !bytes.Contains(c.pend.zone, []byte(`"validUntil":36`)) {
		t.Fatal("snapshot regressed")
	}
	c.PushDay(1, 2, 1, []string{"b"})
	if c.pend.hasDay || c.pend.dataRev != 0 || len(c.pend.status) != 0 || !c.pend.resync {
		t.Fatal(c.pend)
	}
	c.next()
	c.PushDay(2, 2, 1, []string{"c"})
	c.PushDay(1000, 1, 1, []string{"late"})
	if c.pend.dataRev != 2 || len(c.pend.dates) != 1 || c.pend.resync {
		t.Fatal(c.pend)
	}
	c.PushZone(map[string]int{"zoneRev": 2, "validUntil": 17})
	if c.pend.dataRev != 0 || len(c.pend.dates) != 0 || !c.pend.resync {
		t.Fatal("zone carried stale date set")
	}
	c.next()
	c.PushDay(4, 2, 2, []string{"z"})
	c.PushDay(999, 2, 1, []string{"stale"})
	if c.pend.dataRev != 4 || len(c.pend.dates) != 1 {
		t.Fatal(c.pend)
	}
	c.PushResync()
	if c.pend.dataRev != 0 || c.pend.hasDay {
		t.Fatal("explicit resync did not clear all day data")
	}
}

func TestZoneEventFollowsRolledBackClock(t *testing.T) {
	c := testConn(&echo{})
	now := time.Now().Unix()
	window := func(from int64) map[string]int64 {
		return map[string]int64{"zoneRev": 1, "validFrom": from, "validUntil": from + 7200}
	}
	// Model an earlier notification already delivered for the future,
	// followed by the new window after the system clock moved backwards.
	c.PushZone(window(now + 86400))
	c.next()
	c.PushZone(window(now - 3600))
	if len(c.pend.zone) == 0 || c.pend.zoneUntil != now+3600 {
		t.Fatal("the server suppressed a same-rule window covering the current time")
	}
	c.PushZone(window(now + 86400))
	if c.pend.zoneUntil != now+3600 {
		t.Fatal("a late future window displaced current coverage")
	}
	c.PushZone(window(now - 1800))
	if c.pend.zoneUntil != now+5400 {
		t.Fatal("a valid extension was not delivered")
	}
}
