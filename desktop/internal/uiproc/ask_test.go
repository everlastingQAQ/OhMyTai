package uiproc

import (
	"slices"
	"testing"
	"time"
)

func panelRig(t *testing.T) *rig {
	r := newRig(t, false)
	spawn := r.m.d.Spawn
	r.m.d.SpawnPanel = func() (Proc, error) { r.panels.Add(1); return spawn() }
	return r
}

// got is what the window process was sent: "main" or the click.
func (r *rig) got() (out []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.sent {
		if a.Panel == nil {
			out = append(out, "main")
		} else {
			out = append(out, string(a.Panel))
		}
	}
	return out
}

func (r *rig) wants(want ...string) {
	r.t.Helper()
	for i := 0; i < 200 && !slices.Equal(r.got(), want); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if got := r.got(); !slices.Equal(got, want) {
		r.t.Fatalf("sent %v, want %v", got, want)
	}
}

func (r *rig) proc(i int) *fakeProc {
	r.t.Helper()
	for range 200 {
		r.mu.Lock()
		n := len(r.procs)
		r.mu.Unlock()
		if n > i {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.procs[i]
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatal("no process", i)
	return nil
}

func (r *rig) connect(p *fakeProc) {
	r.t.Helper()
	if !r.m.Connected(p.pid) {
		r.t.Fatal("refused")
	}
	r.m.Attached(p.pid)
}

// A click starts a process for the panel and is given to it once it listens.
func TestPanelClicks(t *testing.T) {
	r := panelRig(t)
	if a := r.m.Panel([]byte("one")); a != "panel" || r.panels.Load() != 1 {
		t.Fatal(a)
	}
	r.m.Panel([]byte("two")) // before it listens
	r.wants()
	p := r.proc(0)
	r.connect(p)
	r.wants("one", "two")
	r.m.Panel([]byte("three"))
	r.wants("one", "two", "three")
	r.m.Ready(p.pid)
	// The main window is asked of the same process.
	if a := r.m.Show(); a != "focused" {
		t.Fatal(a)
	}
	r.wants("one", "two", "three", "main")
	if r.spawns.Load() != 1 {
		t.Fatal("a second process")
	}
}

// The main window asked for while the panel's process starts is not lost.
func TestMainWhilePanelStarts(t *testing.T) {
	r := panelRig(t)
	r.m.Panel([]byte("one"))
	r.m.Show()
	r.connect(r.proc(0))
	r.wants("one", "main")
}

func TestLeavingWindow(t *testing.T) {
	for name, c := range map[string]struct {
		asks   func(*Manager)
		panels int32
		spawns int32
		want   []string
	}{
		"nothing more":  {func(*Manager) {}, 1, 1, []string{"one"}},
		"another click": {func(m *Manager) { m.Panel([]byte("two")) }, 2, 2, []string{"one", "two"}},
		"main window":   {func(m *Manager) { m.Panel([]byte("two")); m.Show() }, 1, 2, []string{"one"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := panelRig(t)
			r.m.Panel([]byte("one"))
			p := r.proc(0)
			r.connect(p)
			r.m.Ready(p.pid)
			r.wants("one")
			r.mu.Lock()
			seen := r.sent[0].Seq
			r.mu.Unlock()
			r.m.Leaving(p.pid, seen)
			c.asks(r.m)
			r.m.Disconnected(p.pid)
			p.exit <- 0
			if c.spawns == 2 {
				r.connect(r.proc(1))
				if r.panels.Load() == 1 { // the normal one opens its window by itself
					r.wants("one")
				}
			} else {
				waitState(t, r.m, None)
			}
			r.wants(c.want...)
			if r.panels.Load() != c.panels || r.spawns.Load() != c.spawns {
				t.Fatal(r.panels.Load(), r.spawns.Load())
			}
		})
	}
}

// A request the leaving process never saw goes to the next one.
func TestSentButNotSeen(t *testing.T) {
	r := panelRig(t)
	r.m.Panel([]byte("one"))
	p := r.proc(0)
	r.connect(p)
	r.m.Ready(p.pid)
	r.m.Panel([]byte("two"))
	r.wants("one", "two")
	r.mu.Lock()
	first := r.sent[0].Seq
	r.mu.Unlock()
	r.m.Leaving(p.pid, first)
	p.exit <- 0
	r.connect(r.proc(1))
	r.wants("one", "two", "two")
}

// Where there is no panel the click opens what it opened before.
func TestPanelFallsBack(t *testing.T) {
	t.Run("never offered", func(t *testing.T) {
		r := newRig(t, false)
		if a := r.m.Panel([]byte("one")); a != "started" {
			t.Fatal(a)
		}
	})
	t.Run("no runtime", func(t *testing.T) {
		r := panelRig(t)
		r.wv = "missing"
		if a := r.m.Panel([]byte("one")); a != "native" || r.native.Load() != 1 {
			t.Fatal(a)
		}
		if a := r.m.Panel([]byte("two")); a != "native" || r.native.Load() != 2 || r.spawns.Load() != 0 {
			t.Fatal(a)
		}
	})
	t.Run("start failed", func(t *testing.T) {
		r := panelRig(t)
		r.m.Panel([]byte("one"))
		r.proc(0).exit <- 1
		r.proc(1) // the main window, as a click opened before
		if r.panels.Load() != 1 {
			t.Fatal("tried the panel again")
		}
	})
	t.Run("disconnected", func(t *testing.T) {
		r := panelRig(t)
		r.m.Panel([]byte("one"))
		p := r.proc(0)
		r.connect(p)
		r.m.Ready(p.pid)
		r.m.Disconnected(p.pid)
		if a := r.m.Panel([]byte("two")); a != "focused" || r.spawns.Load() != 1 {
			t.Fatal(a)
		}
		// What was asked before the break is not repeated after it.
		r.connect(p)
		r.wants("one")
	})
}
