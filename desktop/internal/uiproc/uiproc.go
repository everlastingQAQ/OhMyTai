// Package uiproc owns the ui child process (01-design §6.3). The background
// judges the window by its process handle, not by the pipe: EOF only means
// the connection broke. States are none, starting, ready, disconnected and
// adopting. The background never restarts the window by itself.
package uiproc

import (
	"sync"
	"sync/atomic"
	"time"
)

// States.
const (
	None         = "none"
	Starting     = "starting"
	Ready        = "ready"
	Disconnected = "disconnected"
	Adopting     = "adopting"
)

// Proc is a process handle the background owns (child or adopted).
type Proc interface {
	PID() uint32
	// Wait blocks until the process ends and returns its exit code.
	Wait() (code int, err error)
	Kill() error
}

// Deps are the platform operations, injected so the logic tests on Linux.
type Deps struct {
	Spawn         func() (Proc, error)           // CreateProcess("<exe>" --ui)
	SpawnPanel    func() (Proc, error)           // the same with --panel; nil: no panel
	Open          func(pid uint32) (Proc, error) // OpenProcess for adoption
	MutexExists   func() bool                    // OpenMutex(Local\OhMyTai-<SID>-ui)
	WebView2State func() string                  // read-only precheck (registry, files)
	AllowFG       func(pid uint32)               // AllowSetForegroundWindow
	Send          func(Ask)                      // push a request to the connection
	Native        func()                         // open the native status window
	UIDown        func() bool                    // no safe UI endpoint exists
	TrayDown      func() bool                    // repeat activations need native exit
	OnChange      func(Snapshot)                 // tray and status updates
	Now           func() time.Time
	Logf          func(string, ...any)
	Stuck         time.Duration // 15 s
	Probe         time.Duration // 5 s adoption mutex probe
}

// Snapshot is what the tray shows about the window.
type Snapshot struct {
	State    string
	Stuck    bool   // disconnected or adopting for longer than Stuck
	KillID   uint64 // one owned process and one disconnected interval, or zero
	WebView2 string // unknown, ok, missing, failed
}

// Manager is the ownership state machine.
type Manager struct {
	d Deps

	mu         sync.Mutex
	publishing sync.Mutex
	state      string
	proc       Proc
	since      time.Time
	stuck      bool
	slow       bool
	wv2        string
	stopped    atomic.Bool
	launch     chan struct{} // preflight/spawn in progress
	generation uint64
	stopProb   chan struct{}

	sending   sync.Mutex // keeps requests in the order they were made
	seq       uint64
	asks      []queued
	attached  bool // events reach the window process
	panelOnly bool // it was started for the panel, or is being
	leaving   bool // it said it is ending
	leftAt    time.Time
}

// New creates the manager. adopt is true when step 6 found the ui mutex.
func New(d Deps, adopt bool) *Manager {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Logf == nil {
		d.Logf = func(string, ...any) {}
	}
	if d.Stuck == 0 {
		d.Stuck = 15 * time.Second
	}
	if d.Probe == 0 {
		d.Probe = 5 * time.Second
	}
	m := &Manager{d: d, state: None, wv2: "unknown", stopProb: make(chan struct{})}
	if adopt {
		m.state, m.since = Adopting, d.Now()
	}
	return m
}

// Start the periodic checks only after the composition is published.
func (m *Manager) Start() { go m.ticker() }

func (m *Manager) snapshotLocked() Snapshot {
	s := Snapshot{State: m.state, Stuck: m.stuck, WebView2: m.wv2}
	if m.state == Disconnected && m.stuck && m.proc != nil && !m.stopped.Load() {
		s.KillID = m.generation
	}
	return s
}

// setLocked changes the state and returns the snapshot to publish.
func (m *Manager) setLocked(state string) Snapshot {
	if m.state != state {
		m.generation++
		m.state, m.since, m.stuck, m.slow = state, m.d.Now(), false, false
		if state == None {
			m.proc = nil
		}
	}
	return m.snapshotLocked()
}

func (m *Manager) publish(s Snapshot) {
	m.publishing.Lock()
	defer m.publishing.Unlock()
	if m.d.OnChange != nil && !m.stopped.Load() && m.Snapshot() == s {
		m.d.OnChange(s)
	}
}

// PID returns the window process, or 0 if there is none.
func (m *Manager) PID() uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proc == nil {
		return 0
	}
	return m.proc.PID()
}

// Snapshot returns the current view.
func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

// Show handles ui.show. Repeated calls are merged: only state none starts
// a process. Returns "started", "focused" or "native".
func (m *Manager) Show() string {
	return m.show(m.d.TrayDown != nil && m.d.TrayDown())
}

// Open is the native status window's explicit "open main window" action.
func (m *Manager) Open() string { return m.show(false) }

func (m *Manager) show(needExit bool) string {
	m.mu.Lock()
	if m.stopped.Load() {
		m.mu.Unlock()
		return "stopping"
	}
	if (m.d.UIDown != nil && m.d.UIDown()) || (needExit && (m.state != None || m.launch != nil)) {
		m.mu.Unlock()
		m.native()
		return "native"
	}
	if m.goingLocked() {
		m.askLocked(nil)
		m.mu.Unlock()
		return "focused"
	}
	switch m.state {
	case None:
		if m.launch != nil {
			if m.panelOnly {
				m.askLocked(nil) // what is starting has no window of its own
			}
			m.mu.Unlock()
			return "focused"
		}
		m.launch, m.panelOnly = make(chan struct{}), false
		m.mu.Unlock()
		return m.startWindow(false)
	case Starting, Ready:
		// One that is starting to show the main window needs no asking.
		if m.state == Ready || m.panelOnly {
			m.askLocked(nil)
		}
		pid := m.proc.PID()
		m.mu.Unlock()
		m.d.AllowFG(pid)
		m.flush()
		return "focused"
	default: // disconnected, adopting
		stuck := m.d.Now().Sub(m.since) >= m.d.Stuck
		m.mu.Unlock()
		if stuck {
			m.native()
			return "native"
		}
		return "focused"
	}
}

// No registry, file or process operation holds the state mutex. A fast
// child may already be admitting itself, so publish its PID before waking it.
func (m *Manager) startWindow(panel bool) string {
	state := "ok"
	if m.d.WebView2State != nil {
		state = m.d.WebView2State()
	}
	available := state == "ok"
	var p Proc
	var err error
	if available && !m.stopped.Load() && (m.d.UIDown == nil || !m.d.UIDown()) {
		if panel {
			p, err = m.d.SpawnPanel()
		} else {
			p, err = m.d.Spawn()
		}
	}
	m.mu.Lock()
	close(m.launch)
	m.launch = nil
	if m.stopped.Load() {
		m.mu.Unlock()
		if p != nil {
			go m.wait(p)
		}
		return "stopping"
	}
	if !available || err != nil || p == nil {
		if !available {
			m.wv2 = state
		}
		m.asks = nil
		s := m.snapshotLocked()
		m.mu.Unlock()
		if err != nil {
			m.d.Logf("ui_spawn_failed")
		}
		m.publish(s)
		m.native()
		return "native"
	}
	m.proc = p
	m.wv2 = "unknown"
	m.panelOnly, m.attached, m.leaving = panel, false, false
	s := m.setLocked(Starting)
	m.mu.Unlock()
	m.d.AllowFG(p.PID())
	go m.wait(p)
	m.publish(s)
	return "started"
}

func (m *Manager) native() {
	if !m.stopped.Load() && m.d.Native != nil {
		m.d.Native()
	}
}

// wait follows one process handle until it is signalled.
func (m *Manager) wait(p Proc) {
	defer m.release(p)
	code, err := p.Wait()
	m.mu.Lock()
	if m.proc != p {
		m.mu.Unlock()
		return
	}
	wasStarting := m.state == Starting
	if wasStarting && err == nil && (code == 1 || code == 3) {
		// failed before ui.ready: WebView2 did not come up (§4.4)
		if m.wv2 != "missing" {
			m.wv2 = "failed"
		}
	}
	failed := wasStarting && (err != nil || code != 0)
	var unseen []queued
	if m.leaving {
		unseen = m.asks
	}
	panel := m.panelOnly
	m.asks, m.attached, m.panelOnly, m.leaving = nil, false, false, false
	s := m.setLocked(None)
	m.mu.Unlock()
	m.d.Logf("ui_exit code=%d", code)
	m.publish(s)
	switch {
	case failed && panel:
		m.Open() // the click still opens what it opened before the panel
	case failed && m.d.TrayDown != nil && m.d.TrayDown():
		m.native()
	case len(unseen) > 0:
		m.again(unseen)
	}
}

// Adopted handles are explicitly owned. Spawned exec.Cmd handles are
// released by Wait. An adoption losing a race never starts Wait.
func (m *Manager) release(p Proc) {
	if c, ok := p.(interface{ Close() error }); ok {
		if c.Close() != nil {
			m.d.Logf("ui_close_failed")
		}
	}
}

// Connected decides whether a verified ui connection may stay (Admit).
func (m *Manager) Connected(pid uint32) bool {
	m.mu.Lock()
	if wait := m.launch; wait != nil {
		m.mu.Unlock()
		select {
		case <-wait:
		case <-m.stopProb:
			return false
		case <-time.After(2 * time.Second):
			return false
		}
		m.mu.Lock()
	}
	if m.stopped.Load() || m.launch != nil {
		m.mu.Unlock()
		return false
	}
	switch m.state {
	case Starting, Ready, Disconnected:
		ok := m.proc != nil && m.proc.PID() == pid
		var s Snapshot
		if ok && m.state == Disconnected {
			s = m.setLocked(Ready)
		}
		m.mu.Unlock()
		if ok && s.State != "" {
			m.publish(s)
		}
		return ok
	}
	// none or adopting: a window left by a previous background — claim it.
	m.mu.Unlock()
	if m.d.Open == nil {
		return false
	}
	p, err := m.d.Open(pid)
	if err != nil {
		m.d.Logf("ui_adopt_failed")
		return false
	}
	m.mu.Lock()
	if m.stopped.Load() || m.launch != nil || (m.state != None && m.state != Adopting) {
		m.mu.Unlock()
		m.release(p)
		return false
	}
	m.proc = p
	s := m.setLocked(Ready)
	m.mu.Unlock()
	go m.wait(p)
	m.publish(s)
	return true
}

// Ready handles ui.ready from pid.
func (m *Manager) Ready(pid uint32) {
	m.mu.Lock()
	if m.stopped.Load() || m.proc == nil || m.proc.PID() != pid || (m.state != Starting && m.state != Ready) {
		m.mu.Unlock()
		return
	}
	m.wv2 = "ok"
	m.attached = !m.leaving
	s := m.setLocked(Ready)
	m.mu.Unlock()
	m.publish(s)
	m.flush()
}

// WebView2 records ui.status from the window.
func (m *Manager) WebView2(pid uint32, state string) {
	m.mu.Lock()
	if m.stopped.Load() || m.proc == nil || m.proc.PID() != pid || m.state == Disconnected {
		m.mu.Unlock()
		return
	}
	m.wv2 = state
	s := m.snapshotLocked()
	m.mu.Unlock()
	m.publish(s)
}

// Disconnected is the end of a ui connection.
func (m *Manager) Disconnected(pid uint32) {
	m.mu.Lock()
	if m.proc != nil && m.proc.PID() == pid {
		m.attached = false
		if !m.leaving {
			m.asks = nil // a click is worth nothing later
		}
	}
	if m.proc == nil || m.proc.PID() != pid || (m.state != Ready && m.state != Starting) {
		m.mu.Unlock()
		return
	}
	s := m.setLocked(Disconnected)
	m.mu.Unlock()
	m.publish(s)
}

// Kill accepts only the ticket from the displayed confirmation. The same
// process reconnecting, even briefly, invalidates that ticket.
func (m *Manager) Kill(id uint64) {
	m.mu.Lock()
	if id == 0 || m.snapshotLocked().KillID != id {
		m.mu.Unlock()
		return
	}
	m.generation++ // consume the confirmation even if termination fails
	err := m.proc.Kill()
	s := m.snapshotLocked()
	m.mu.Unlock()
	if err != nil {
		m.d.Logf("ui_end_failed")
		m.publish(s)
	}
}

// Stop never waits for a launch, precheck, process operation or logging.
func (m *Manager) Stop() {
	if m.stopped.CompareAndSwap(false, true) {
		close(m.stopProb)
	}
}

// ticker marks stuck states and probes the mutex while adopting.
func (m *Manager) ticker() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	lastProbe := m.d.Now()
	for {
		select {
		case <-m.stopProb:
			return
		case <-tick.C:
		}
		m.tick(&lastProbe)
	}
}

func (m *Manager) tick(lastProbe *time.Time) {
	now := m.d.Now()
	m.mu.Lock()
	var pub *Snapshot
	var slow bool
	switch m.state {
	case Disconnected, Adopting:
		if !m.stuck && now.Sub(m.since) >= m.d.Stuck {
			m.stuck = true
			s := m.snapshotLocked()
			pub = &s
		}
	case Starting:
		if !m.slow && now.Sub(m.since) >= m.d.Stuck {
			m.slow = true // ui_slow: log only, never kill or restart
			slow = true
		}
	}
	probe := m.state == Adopting && now.Sub(*lastProbe) >= m.d.Probe
	m.mu.Unlock()
	if slow {
		m.d.Logf("ui_slow")
	}
	if pub != nil {
		m.publish(*pub)
	}
	if probe {
		*lastProbe = now
		if m.d.MutexExists != nil && !m.d.MutexExists() {
			m.mu.Lock()
			var s Snapshot
			if m.state == Adopting {
				s = m.setLocked(None)
			}
			m.mu.Unlock()
			if s.State != "" {
				m.publish(s)
			}
		}
	}
}
