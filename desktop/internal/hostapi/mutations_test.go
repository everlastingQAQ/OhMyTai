package hostapi

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/supervisor"
)

func TestStrictMutationParameters(t *testing.T) {
	e := start(t, true, time.UTC)
	st := e.waitPhase(supervisor.Recording)
	ui := e.dial(ipc.RoleUI)
	v, _ := e.sup.SettingsGet()
	for _, patch := range []string{
		`{"paused":false}`, `{"consent":{"granted":true}}`, `{"rev":7}`,
		`{"autostart":true,"sites":{"enabled":true}}`,
		`{"apps":[{"exe":"editor.exe","name":"Editor","category":"Work","source":"catalog"}]}`,
		`{"apps":[{"exe":"editor.exe","name":"Editor","category":"Study","policy":"Exclude"}]}`,
		`{"Autostart":true}`, `{"autostart":false,"autostart":true}`, `{"apps":null}`, `{}`,
	} {
		p := json.RawMessage(fmt.Sprintf(`{"rev":%d,"patch":%s}`, v.Rev, patch))
		if _, err := ui.call(t, "settings.update", p); err == nil || err.Code != ipc.CodeBadRequest {
			t.Fatal("accepted invalid patch", patch, err)
		}
	}
	if _, err := ui.call(t, "capture.setPaused", json.RawMessage(`{"paused":true,"baseRev":0,"Paused":false}`)); err == nil || err.Code != ipc.CodeBadRequest {
		t.Fatal(err)
	}
	next, _ := e.sup.SettingsGet()
	if next.Rev != v.Rev || e.sup.Status().CaptureRev != st.CaptureRev {
		t.Fatal("mutated on bad_request")
	}
}

func TestDetachedConnectionWithFreshRequest(t *testing.T) {
	e := start(t, true, time.UTC)
	st := e.waitPhase(supervisor.Recording)
	p, err := e.sup.SetPaused(true, st.CaptureRev)
	if err != nil {
		t.Fatal(err)
	}
	old := e.dial(ipc.RoleUI)
	if _, e := old.call(t, "status.get", nil); e != nil {
		t.Fatal(e)
	}
	e.api.mu.Lock()
	var conn *ipc.ServerConn
	for key := range e.api.conns {
		conn = key
	}
	e.api.mu.Unlock()
	if conn == nil {
		t.Fatal("not attached")
	}
	old.Close()
	next := e.dial(ipc.RoleUI)
	if _, e := next.call(t, "status.get", nil); e != nil {
		t.Fatal(e)
	}
	v, _ := e.sup.SettingsGet()
	for m, arg := range map[string]any{
		"capture.setPaused": map[string]any{"paused": false, "baseRev": p.CaptureRev},
		"settings.update":   map[string]any{"rev": v.Rev, "patch": map[string]bool{"autostart": true}},
		"ui.ready":          struct{}{},
		"ui.status":         map[string]string{"webview2": "failed"},
	} {
		raw, _ := json.Marshal(arg)
		if _, err := e.api.Call(context.Background(), conn, m, raw); err == nil {
			t.Fatal(m)
		}
	}
	view, _ := e.sup.SettingsGet()
	if curr := e.sup.Status(); curr.Phase != supervisor.Paused || curr.UI.WebView2 == "failed" || view.Rev != v.Rev {
		t.Fatal(curr)
	}
}

func TestCategoryPatchOverPipe(t *testing.T) {
	e := start(t, true, time.UTC)
	e.waitPhase(supervisor.Recording)
	ui := e.dial(ipc.RoleUI)
	v, _ := e.sup.SettingsGet()
	for _, patch := range []string{
		`{"category":{"action":"remove","id":"Work"},"autostart":true}`,
		`{"category":{"action":"remove","id":"Work","extra":1}}`,
		`{"category":{"id":"Work"}}`, `{"category":{"action":"add","id":"k1a2b3c4d","at":null}}`, `{"category":null}`,
	} {
		p := json.RawMessage(fmt.Sprintf(`{"rev":%d,"patch":%s}`, v.Rev, patch))
		if _, err := ui.call(t, "settings.update", p); err == nil || err.Code != ipc.CodeBadRequest {
			t.Fatal("accepted invalid patch", patch, err)
		}
	}
	p := json.RawMessage(fmt.Sprintf(`{"rev":%d,"patch":{"category":{"action":"add","id":"k1a2b3c4d","name":"写作","colour":"moss","apps":["editor.exe"],"at":0}}}`, v.Rev))
	out, err := ui.call(t, "settings.update", p)
	if err != nil || string(out) != fmt.Sprintf(`{"rev":%d,"reconfiguring":false}`, v.Rev+1) {
		t.Fatal(string(out), err)
	}
	out, err = ui.call(t, "settings.get", nil)
	var got supervisor.SettingsView
	if err != nil || json.Unmarshal(out, &got) != nil || len(got.Settings.Categories) != 6 ||
		got.Settings.Categories[0].ID != "k1a2b3c4d" || got.Settings.Apps[0].Category != "k1a2b3c4d" {
		t.Fatal(string(out), err)
	}
}
