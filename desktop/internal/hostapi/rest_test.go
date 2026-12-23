package hostapi

import (
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/supervisor"
)

// Long reads, icons and a window that goes leave memory behind; nothing else does.
func TestBurstsAreTold(t *testing.T) {
	e := start(t, true, time.UTC)
	var bursts atomic.Int32
	e.api.Burst = func() { bursts.Add(1) }
	e.waitPhase(supervisor.Recording)
	if n := e.api.Windows(); n != 0 {
		t.Fatal("windows before any", n)
	}
	c := e.dial(ipc.RoleUI)
	for _, m := range []struct {
		name  string
		p     any
		burst int32
	}{
		{"status.get", nil, 0},
		{"day.read", map[string]any{"date": "2026-12-01", "zoneRev": 1}, 0},
		{"days.read", map[string]any{"from": "2026-12-01", "to": "2026-12-02", "zoneRev": 1}, 1},
		{"apps.describe", map[string]any{"rev": 1, "keys": []string{"editor.exe"}}, 1},
	} {
		before := bursts.Load()
		c.call(t, m.name, m.p)
		if got := bursts.Load() - before; got != m.burst {
			t.Errorf("%s: %d, want %d", m.name, got, m.burst)
		}
	}
	if n := e.api.Windows(); n != 1 {
		t.Fatal("windows", n)
	}
	before := bursts.Load()
	c.Close()
	for end := time.Now().Add(5 * time.Second); bursts.Load() == before; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a window that has gone")
		}
	}
	if n := e.api.Windows(); n != 0 {
		t.Fatal("windows after it", n)
	}
}
