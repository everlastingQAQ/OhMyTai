package uiproc

import "slices"

// What the window process is asked for, from the moment it is asked until a
// window process is known to have it: a click may arrive while one is still
// starting, or as one is about to end.

// Ask is one request: the main window, or with Panel a click at the tray icon.
type Ask struct {
	Seq   uint64
	Panel []byte // nil: the main window
}

const maxAsks = 4

type queued struct {
	Ask
	sent bool
}

// Panel handles a click at the tray icon. Where there can be no panel the
// click does what it did before there was one: it opens the main window.
// Returns "panel", "stopping" or what Open returns.
func (m *Manager) Panel(click []byte) string {
	m.mu.Lock()
	if m.stopped.Load() {
		m.mu.Unlock()
		return "stopping"
	}
	if m.d.SpawnPanel == nil || (m.d.UIDown != nil && m.d.UIDown()) || m.wv2 == "missing" || m.wv2 == "failed" {
		m.mu.Unlock()
		return m.Open()
	}
	if m.goingLocked() {
		m.askLocked(click)
		m.mu.Unlock()
		return "panel"
	}
	switch m.state {
	case None:
		m.askLocked(click)
		if m.launch != nil {
			m.mu.Unlock()
			return "panel"
		}
		m.launch, m.panelOnly = make(chan struct{}), true
		m.mu.Unlock()
		if r := m.startWindow(true); r != "started" {
			return r
		}
		return "panel"
	case Starting, Ready:
		m.askLocked(click)
		pid := m.proc.PID()
		m.mu.Unlock()
		m.d.AllowFG(pid)
		m.flush()
		return "panel"
	default: // disconnected, adopting
		m.mu.Unlock()
		return m.Open()
	}
}

// goingLocked: the window said it is leaving and has not been long about it.
func (m *Manager) goingLocked() bool {
	return m.leaving && m.proc != nil && m.d.Now().Sub(m.leftAt) < m.d.Stuck
}

func (m *Manager) askLocked(panel []byte) {
	m.seq++
	if len(m.asks) == maxAsks {
		m.asks = m.asks[1:]
	}
	m.asks = append(m.asks, queued{Ask: Ask{m.seq, panel}})
}

// flush sends a connected window what it has not been sent, in order.
func (m *Manager) flush() {
	m.sending.Lock()
	defer m.sending.Unlock()
	var out []Ask
	m.mu.Lock()
	if m.attached && !m.stopped.Load() {
		for i := range m.asks {
			if !m.asks[i].sent {
				m.asks[i].sent = true
				out = append(out, m.asks[i].Ask)
			}
		}
	}
	m.mu.Unlock()
	for _, a := range out {
		if m.d.Send != nil {
			m.d.Send(a)
		}
	}
}

// Attached is the moment events reach the window process pid.
func (m *Manager) Attached(pid uint32) {
	m.mu.Lock()
	if m.proc != nil && m.proc.PID() == pid && !m.leaving {
		m.attached = true
	}
	m.mu.Unlock()
	m.flush()
}

// Leaving is a window process ending by its own choice. seq is the latest
// request it has seen; what came after is for the next one.
func (m *Manager) Leaving(pid uint32, seq uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proc == nil || m.proc.PID() != pid {
		return
	}
	m.leaving, m.leftAt, m.attached = true, m.d.Now(), false
	m.asks = slices.DeleteFunc(m.asks, func(q queued) bool { return q.Seq <= seq })
}

// again asks a new window process for what the last one did not see. Whoever
// asked for the main window meanwhile gets that.
func (m *Manager) again(asks []queued) {
	if slices.ContainsFunc(asks, func(q queued) bool { return q.Panel == nil }) {
		m.Open()
		return
	}
	for _, q := range asks {
		m.Panel(q.Panel)
	}
}
