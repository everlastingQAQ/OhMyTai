package hostapi

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
)

// T-F6: observe both directions of the byte stream, including handshake,
// responses and unsolicited events. Keep synthetic frames in memory only.
type tapped struct {
	ipc.Conn
	mu             sync.Mutex
	sent, received bytes.Buffer
}

func (c *tapped) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.mu.Lock()
	c.received.Write(p[:n])
	c.mu.Unlock()
	return n, err
}
func (c *tapped) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.mu.Lock()
	c.sent.Write(p[:n])
	c.mu.Unlock()
	return n, err
}

var wireFields = strings.Fields(`
 t magic proto min max build role client epoch caps limits maxFrame maxInflight
 id m p deadlineMs ok r e code retry seq n reason action
 statusRev settingsRev phase stop captureRev paused consent apps tray ipc read settings zone sites
 ui write seenLost seenUnconfirmed firstDate lastExit lastLost lastUnconfirmed unclean settled storeGen namesRev corrections correctionsRev autostartState
 webview2 enabled available state class skipped lost unconfirmed pending committed full near delayed
 zoneRev dataRev date dates day runs start end validFrom validUntil
 from to days targets categories uses keys cacheOnly
 version rev autostart domains granted textVersion exe name category policy source mode colour
 patch reconfiguring baseRev saved for resumes overdue
 ask click icon bar l t r b keyboard downAt
 language languageChoice
 Version Snapshot Unified Targets Keys Zone Apps
 Date TotalSeconds HourlySeconds CategorySeconds Timeline Ranking AppsRanking Details
 Start End App Domain Category Kind Name Seconds Reason Offset
`)

func allowedWireData(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, value := range x {
			if k == "CategorySeconds" {
				categories, ok := value.(map[string]any)
				if !ok {
					return false
				}
				for name, seconds := range categories {
					if !slices.Contains([]string{"work", "study", "communication", "entertainment", "other"}, name) {
						return false
					}
					if _, ok := seconds.(float64); !ok {
						return false
					}
				}
				continue
			}
			if !slices.Contains(wireFields, k) || !allowedWireData(value) {
				return false
			}
		}
	case []any:
		for _, item := range x {
			if !allowedWireData(item) {
				return false
			}
		}
	case string:
		return !strings.ContainsAny(x, `/\`) && !strings.Contains(x, "synthetic-private")
	}
	return true
}
func (c *tapped) inspect(t *testing.T, frames map[string]int, events map[string]int) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, buf := range []*bytes.Buffer{&c.sent, &c.received} {
		for buf.Len() > 0 {
			if buf.Len() < 4 {
				t.Fatal("incomplete frame header")
			}
			n := int(binary.LittleEndian.Uint32(buf.Next(4)))
			if n == 0 || n > buf.Len() {
				t.Fatal("incomplete frame", n)
			}
			var body map[string]any
			if json.Unmarshal(buf.Next(n), &body) != nil {
				t.Fatal("invalid JSON frame")
			}
			kind, _ := body["t"].(string)
			if !allowedWireData(body) {
				t.Fatalf("unexpected field or text in %s frame", kind)
			}
			frames[kind]++
			if kind == "evt" {
				name, _ := body["n"].(string)
				events[name]++
			}
		}
	}
}

func TestSyntheticWirePrivacy(t *testing.T) {
	for _, key := range []string{"pid", "path", "title", "url", "at", "message", "query", "processId"} {
		if allowedWireData(map[string]any{"r": []any{map[string]any{key: 1}}}) {
			t.Fatal("unexpected key allowed", key)
		}
	}
	for _, text := range []string{`C:\synthetic\editor.exe`, "https://example.invalid", "synthetic-private"} {
		if allowedWireData(map[string]any{"name": text}) {
			t.Fatal("untrusted text allowed")
		}
	}
	if !allowedWireData(map[string]any{"m": "apps.describe", "p": map[string]any{"rev": 1, "keys": []any{"v0123456789abcdef0123456789abcdef"}, "cacheOnly": true}}) {
		t.Fatal("apps.describe cacheOnly rejected by wire allowlist")
	}
	e := start(t, false, time.UTC)
	e.waitPhase(supervisor.ConsentNeeded)
	got := make(chan string, 128)
	dial := func(l *ipc.MemListener, role string) (*ipc.Client, *tapped) {
		raw, err := l.Dial()
		if err != nil {
			t.Fatal(err)
		}
		tap := &tapped{Conn: raw}
		c, err := ipc.Dial(tap, role, "b", 16<<20, func(ev ipc.Event) { got <- ev.N })
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c, tap
	}
	ui, uiTap := dial(e.ui, ipc.RoleUI)
	ctl, ctlTap := dial(e.ctl, ipc.RoleActivate)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	call := func(c *ipc.Client, m string, p any) json.RawMessage {
		r, err := c.Call(ctx, m, p)
		if err != nil {
			t.Fatal(m, err)
		}
		return r
	}
	seen := map[string]bool{}
	waitFor := func(name string) {
		for !seen[name] {
			select {
			case n := <-got:
				seen[n] = true
			case <-ctx.Done():
				t.Fatal("missing event", name)
			}
		}
	}
	call(ctl, "status.get", nil)
	call(ctl, "ui.show", nil)
	call(ui, "ui.ready", nil)
	call(ui, "ui.status", map[string]string{"webview2": "ok"})
	call(ui, "status.get", nil)
	call(ui, "zone.get", nil)
	call(ui, "settings.get", nil)
	v, _ := e.sup.SettingsGet()
	apps := []supervisor.AppPatch{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
	call(ui, "settings.update", map[string]any{"rev": v.Rev, "patch": supervisor.Patch{Apps: &apps}})
	call(ui, "consent.grant", map[string]any{"statusRev": e.sup.Status().StatusRev, "textVersion": settings.ConsentTextVersion})
	e.waitPhase(supervisor.Recording)
	call(ui, "settings.get", nil)
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for i := -1; i <= 30; i++ {
		e.feed.in <- idleSample(at, i)
	}
	waitFor("day.changed")
	b := call(ui, "day.read", map[string]any{"zoneRev": 1, "date": "2026-12-01"})
	if !bytes.Contains(b, []byte("Editor")) {
		t.Fatal("no recorded timeline in V2 result")
	}
	b = call(ui, "days.read", map[string]any{"zoneRev": 1, "from": "2026-11-30", "to": "2026-12-01"})
	if !bytes.Contains(b, []byte("Editor")) {
		t.Fatal("no recorded use in the sums")
	}
	call(ui, "capture.setPaused", map[string]any{"paused": true, "baseRev": e.sup.Status().CaptureRev, "for": "1h"})
	if e.sup.Status().Resumes == "" {
		t.Fatal("no end of the pause")
	}
	if _, err := ui.Call(ctx, "phase.retry", map[string]any{"statusRev": 1}); err == nil || err.Code != ipc.CodeUnavailable {
		t.Fatal(err)
	}
	if _, err := ui.Call(ctx, "capture.setPaused", map[string]any{"paused": false, "baseRev": 0}); err == nil || err.Code != ipc.CodeConflict {
		t.Fatal(err)
	}
	e.api.OnZone()
	waitFor("zone.changed")
	e.api.Focus(1)
	waitFor("ui.focus")
	e.api.Panel(json.RawMessage(`{"ask":2,"click":{"icon":{"l":1,"t":2,"r":3,"b":4},"bar":{"l":0,"t":0,"r":0,"b":0},"keyboard":false,"downAt":5}}`))
	waitFor("ui.panel")
	e.api.each(func(c *ipc.ServerConn) { c.PushResync() })
	waitFor("resync")
	e.api.Exiting()
	waitFor("app.exiting")
	waitFor("status.changed")
	ui.Close()
	ctl.Close()
	frames, events := map[string]int{}, map[string]int{}
	uiTap.inspect(t, frames, events)
	ctlTap.inspect(t, frames, events)
	if frames["req"] != frames["res"] || frames["req"] != 15 || frames["welcome"] != 2 || frames["hello"] != 2 || len(events) != 7 {
		t.Fatal(frames, events)
	}
	t.Logf("synthetic UI + activation, frames=%v events=%v, wire-field allowlist passed", frames, events)
}
