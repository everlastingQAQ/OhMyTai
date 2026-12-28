//go:build !windows

package tray

import "sync"

// Tray off Windows records views only (used by tests of the wiring).
type Tray struct {
	mu    sync.Mutex
	cb    Callbacks
	last  View
	shown int
}

func New(cb Callbacks) *Tray { return &Tray{cb: cb} }
func (t *Tray) Start() {
	if t.cb.TrayState != nil {
		t.cb.TrayState("ok")
	}
}
func (t *Tray) Update(v View)       { t.mu.Lock(); t.last = v; t.mu.Unlock() }
func (t *Tray) ShowStatus()         { t.mu.Lock(); t.shown++; t.mu.Unlock() }
func (t *Tray) StatusShows() int    { t.mu.Lock(); defer t.mu.Unlock(); return t.shown }
func (t *Tray) Balloon(_, _ string) {}
func (t *Tray) Remind(_, _ string)  {}
func (t *Tray) Available() bool     { return false }
func (t *Tray) Close()              {}

// Last returns the last view (tests).
func (t *Tray) Last() View { t.mu.Lock(); defer t.mu.Unlock(); return t.last }
