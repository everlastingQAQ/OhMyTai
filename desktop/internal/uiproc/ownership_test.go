package uiproc

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type owned struct {
	fakeProc
	closed atomic.Int32
	waited atomic.Int32
}

func (p *owned) Close() error       { p.closed.Add(1); return nil }
func (p *owned) Wait() (int, error) { p.waited.Add(1); return p.fakeProc.Wait() }

func TestLosingAdoptionAndWaitReleaseOneHandleEach(t *testing.T) {
	r := newRig(t, true)
	paused, release := make(chan struct{}), make(chan struct{})
	p := &owned{fakeProc: fakeProc{pid: 21, exit: make(chan int, 1)}}
	q := &owned{fakeProc: fakeProc{pid: 22, exit: make(chan int, 1)}}
	r.m.d.Open = func(id uint32) (Proc, error) {
		if id == p.pid {
			close(paused)
			<-release
			return p, nil
		}
		return q, nil
	}
	result := make(chan bool, 1)
	go func() { result <- r.m.Connected(p.pid) }()
	<-paused
	if !r.m.Connected(q.pid) {
		t.Fatal("failed to adopt")
	}
	close(release)
	if <-result || p.closed.Load() != 1 || p.waited.Load() != 0 || q.closed.Load() != 0 {
		t.Fatal("lost adoption handle")
	}
	q.exit <- 0
	waitState(t, r.m, None)
	for range 100 {
		if q.closed.Load() == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if q.closed.Load() != 1 || q.waited.Load() != 1 {
		t.Fatal("release order")
	}
}

func TestStopNotBlockedByPreflightOrSpawn(t *testing.T) {
	for _, where := range []string{"preflight", "spawn"} {
		t.Run(where, func(t *testing.T) {
			r := newRig(t, false)
			paused, release := make(chan struct{}), make(chan struct{})
			p := &owned{fakeProc: fakeProc{pid: 1, exit: make(chan int, 1)}}
			if where == "preflight" {
				r.m.d.WebView2State = func() string { close(paused); <-release; return "ok" }
			} else {
				r.m.d.Spawn = func() (Proc, error) { close(paused); <-release; return p, nil }
			}
			result := make(chan string, 1)
			go func() { result <- r.m.Show() }()
			<-paused
			done := make(chan struct{})
			go func() {
				_ = r.m.Snapshot()
				r.m.Stop()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(300 * time.Millisecond):
				t.Fatal("stop or snapshot blocked")
			}
			if r.m.Show() != "stopping" {
				t.Fatal("activation accepted")
			}
			close(release)
			if <-result != "stopping" || r.spawns.Load() != 0 {
				t.Fatal("lost stop")
			}
			if where == "spawn" {
				p.exit <- 0
				for range 200 {
					if p.closed.Load() > 0 {
						break
					}
					time.Sleep(time.Millisecond)
				}
				if p.closed.Load() != 1 || p.waited.Load() != 1 {
					t.Fatal("late spawn leaked")
				}
			}
		})
	}
}

func TestUnavailableTrayFallbackAndPrivateDiagnostics(t *testing.T) {
	r := newRig(t, false)
	r.m.d.TrayDown = func() bool { return true }
	if r.m.Show() != "started" || r.m.Show() != "native" {
		t.Fatal("initial consent or fallback unreachable")
	}
	p := r.procs[0]
	r.m.Ready(p.pid)
	if r.m.Show() != "native" || r.m.Open() != "focused" || r.native.Load() != 2 {
		t.Fatal("fallback loop")
	}
	p.exit <- 0
	waitState(t, r.m, None)
	other := newRig(t, false)
	var lines []string
	other.m.d.Logf = func(format string, args ...any) {
		lines = append(lines, format)
		if len(args) != 0 || strings.Contains(format, "sensitive") {
			t.Error("raw error or PID logged")
		}
	}
	other.m.d.Spawn = func() (Proc, error) { return nil, errors.New("sensitive") }
	other.m.d.Open = func(uint32) (Proc, error) { return nil, errors.New("sensitive") }
	if other.m.Connected(8675309) || other.m.Show() != "native" || len(lines) != 2 {
		t.Fatal(lines)
	}
}

func TestKillConfirmationCannotHitReplacementEvenIfStuck(t *testing.T) {
	r := newRig(t, false)
	stale := func() *fakeProc {
		r.m.Show()
		p := r.procs[len(r.procs)-1]
		r.m.Ready(p.pid)
		r.m.Disconnected(p.pid)
		r.c.add(20 * time.Second)
		r.tick()
		return p
	}
	old := stale()
	id := r.m.Snapshot().KillID
	if id == 0 {
		t.Fatal("no confirmation")
	}
	old.exit <- 0
	waitState(t, r.m, None)
	replacement := stale()
	next := r.m.Snapshot().KillID
	if next == 0 || next == id {
		t.Fatal("same confirmation")
	}
	r.m.Kill(id)
	if replacement.kill.Load() != 0 {
		t.Fatal("killed replacement")
	}
	r.m.Kill(next)
	waitState(t, r.m, None)
	if replacement.kill.Load() != 1 {
		t.Fatal("replacement confirmation did not work")
	}
}
