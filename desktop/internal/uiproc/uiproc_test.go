package uiproc

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeProc struct {
	pid  uint32
	exit chan int
	kill atomic.Int32
}

func (p *fakeProc) PID() uint32        { return p.pid }
func (p *fakeProc) Wait() (int, error) { return <-p.exit, nil }
func (p *fakeProc) Kill() error        { p.kill.Add(1); p.exit <- 1; return nil }

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type rig struct {
	t      *testing.T
	m      *Manager
	c      *clock
	spawns atomic.Int32
	native atomic.Int32
	focus  atomic.Int32
	procs  []*fakeProc
	panels atomic.Int32 // of the spawns, those for the panel
	sent   []Ask
	mu     sync.Mutex
	wv     string
	mutex  atomic.Bool
	lastT  time.Time
}

func newRig(t *testing.T, adopt bool) *rig {
	r := &rig{t: t, c: &clock{t: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}, wv: "ok"}
	r.mutex.Store(adopt)
	r.m = New(Deps{
		Spawn: func() (Proc, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.spawns.Add(1)
			p := &fakeProc{pid: uint32(100 + len(r.procs)), exit: make(chan int, 1)}
			r.procs = append(r.procs, p)
			return p, nil
		},
		Open:          func(pid uint32) (Proc, error) { return &fakeProc{pid: pid, exit: make(chan int, 1)}, nil },
		MutexExists:   func() bool { return r.mutex.Load() },
		WebView2State: func() string { return r.wv },
		AllowFG:       func(uint32) {},
		Send: func(a Ask) {
			r.mu.Lock()
			r.sent = append(r.sent, a)
			r.mu.Unlock()
			if a.Panel == nil {
				r.focus.Add(1)
			}
		},
		Native: func() { r.native.Add(1) },
		Now:    r.c.now,
	}, adopt)
	r.lastT = r.c.now()
	t.Cleanup(r.m.Stop)
	return r
}

func (r *rig) tick() { r.m.tick(&r.lastT) }

func waitState(t *testing.T, m *Manager, want string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if m.Snapshot().State == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("state %s, want %s", m.Snapshot().State, want)
}

// T-U5 (logic): repeated show during starting starts one process.
func TestShowMerges(t *testing.T) {
	r := newRig(t, false)
	if a := r.m.Show(); a != "started" {
		t.Fatal(a)
	}
	for range 5 {
		if a := r.m.Show(); a != "focused" {
			t.Fatal(a)
		}
	}
	if r.spawns.Load() != 1 {
		t.Fatal("spawned", r.spawns.Load())
	}
	p := r.procs[0]
	if r.m.Connected(999) {
		t.Fatal("stranger admitted while starting (ui_exists)")
	}
	if !r.m.Connected(p.pid) {
		t.Fatal("own child refused")
	}
	r.m.Ready(p.pid)
	waitState(t, r.m, Ready)
	r.m.Show()
	if r.focus.Load() != 1 {
		t.Fatal("ready show focuses")
	}
}

// T-U1/T-U2 (logic): EOF with a live handle is disconnected; 15 s later
// show opens the native window; the handle signalled means none; never
// restarted automatically.
func TestDisconnectedAndExit(t *testing.T) {
	r := newRig(t, false)
	r.m.Show()
	p := r.procs[0]
	r.m.Connected(p.pid)
	r.m.Ready(p.pid)
	r.m.Disconnected(p.pid)
	waitState(t, r.m, Disconnected)
	if a := r.m.Show(); a != "focused" || r.spawns.Load() != 1 {
		t.Fatal(a)
	}
	r.c.add(16 * time.Second)
	r.tick()
	if !r.m.Snapshot().Stuck {
		t.Fatal("stuck after 15 s")
	}
	if a := r.m.Show(); a != "native" || r.native.Load() != 1 {
		t.Fatal(a)
	}
	oldID := r.m.Snapshot().KillID
	if oldID == 0 {
		t.Fatal("no bound confirmation")
	}
	// same pid reconnects
	if !r.m.Connected(p.pid) {
		t.Fatal("reconnect")
	}
	waitState(t, r.m, Ready)
	r.m.Kill(oldID)
	if p.kill.Load() != 0 {
		t.Fatal("confirmation survived reconnect")
	}
	r.m.Disconnected(p.pid)
	r.c.add(16 * time.Second)
	r.tick()
	nextID := r.m.Snapshot().KillID
	r.m.Kill(oldID)
	if p.kill.Load() != 0 || nextID == oldID {
		t.Fatal("same PID, new stale interval")
	}
	r.m.Kill(nextID)
	waitState(t, r.m, None)
	if p.kill.Load() != 1 {
		t.Fatal("valid confirmation did not end exactly one window")
	}
	time.Sleep(20 * time.Millisecond)
	if r.spawns.Load() != 1 {
		t.Fatal("restarted by itself")
	}
}

// Exit code 3 before ready marks WebView2 failed; the precheck failing opens native.
func TestWebView2(t *testing.T) {
	r := newRig(t, false)
	r.m.Show()
	r.procs[0].exit <- 3
	waitState(t, r.m, None)
	if r.m.Snapshot().WebView2 != "failed" {
		t.Fatal(r.m.Snapshot())
	}
	for _, state := range []string{"missing", "failed"} {
		r.wv = state
		if a := r.m.Show(); a != "native" || r.spawns.Load() != 1 || r.m.Snapshot().WebView2 != state {
			t.Fatal(a, r.m.Snapshot())
		}
	}
}

// T-U3 (logic): adopting claims the first verified ui by pid; the mutex
// vanishing means none.
func TestAdopt(t *testing.T) {
	r := newRig(t, true)
	if r.m.Snapshot().State != Adopting {
		t.Fatal()
	}
	if a := r.m.Show(); a != "focused" || r.spawns.Load() != 0 {
		t.Fatal(a)
	}
	if !r.m.Connected(4242) {
		t.Fatal("adopt")
	}
	waitState(t, r.m, Ready)

	r2 := newRig(t, true)
	r2.mutex.Store(false)
	r2.c.add(6 * time.Second)
	r2.tick()
	waitState(t, r2.m, None)
	if a := r2.m.Show(); a != "started" {
		t.Fatal(a)
	}
}

func TestStopping(t *testing.T) {
	r := newRig(t, false)
	r.m.Stop()
	if a := r.m.Show(); a != "stopping" || r.spawns.Load() != 0 {
		t.Fatal(a)
	}
}
