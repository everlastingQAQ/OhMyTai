package hostapi

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/websites"
)

type fakeWebsites struct {
	mu      sync.Mutex
	changes []websites.Change
	err     error
}

func (f *fakeWebsites) View() (websites.View, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return websites.View{Enabled: true, Omit: []string{"a.example"}}, f.err
}

func (f *fakeWebsites) Update(c websites.Change) (websites.View, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changes = append(f.changes, c)
	return websites.View{Omit: []string{}}, f.err
}

func (f *fakeWebsites) SiteIcons(hosts []string) (map[string][]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string][]byte{}
	for _, host := range hosts {
		if host == "a.example" {
			out[host] = []byte("png")
		}
	}
	return out, f.err
}

func (f *fakeWebsites) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func TestWebsites(t *testing.T) {
	e := start(t, true, time.UTC)
	f := &fakeWebsites{}
	e.api.Websites = f
	e.waitPhase(supervisor.Recording)
	ui := e.dial(ipc.RoleUI)

	raw, werr := ui.call(t, "websites.get", map[string]any{})
	var v websites.View
	if werr != nil || json.Unmarshal(raw, &v) != nil || !v.Enabled || len(v.Omit) != 1 {
		t.Fatal(werr, string(raw))
	}
	if _, err := ui.call(t, "websites.update", map[string]any{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	if _, err := ui.call(t, "websites.update", map[string]any{"omit": "bank.example"}); err != nil {
		t.Fatal(err)
	}
	if len(f.changes) != 2 || f.changes[0].Enabled == nil || *f.changes[0].Enabled || f.changes[1].Omit != "bank.example" || f.changes[1].Enabled != nil {
		t.Fatalf("%+v", f.changes)
	}

	// What is not asked for is not passed on.
	for _, p := range []map[string]any{{"enabled": "yes"}, {"path": "/x"}, {"omit": strings.Repeat("a", 3000)}, {"keep": strings.Repeat("a", 300)}} {
		if _, err := ui.call(t, "websites.update", p); err == nil || err.Code != ipc.CodeBadRequest {
			t.Fatal(p, err)
		}
	}
	if len(f.changes) != 2 {
		t.Fatal("passed on", f.changes)
	}
	act := e.dial(ipc.RoleActivate)
	if _, err := act.call(t, "websites.get", map[string]any{}); err == nil || err.Code != ipc.CodeForbidden {
		t.Fatal(err)
	}

	raw, werr = ui.call(t, "websites.icons", map[string]any{"sites": []string{"a.example", "b.example"}})
	if werr != nil || string(raw) != `{"icons":{"a.example":"cG5n"}}` {
		t.Fatal(werr, string(raw))
	}
	many := make([]string, MaxIconSites+1)
	for i := range many {
		many[i] = "a.example"
	}
	for _, p := range []map[string]any{{}, {"sites": []string{}}, {"sites": many}, {"sites": []string{strings.Repeat("a", 300)}}, {"sites": "a.example"}} {
		if _, err := ui.call(t, "websites.icons", p); err == nil || err.Code != ipc.CodeBadRequest {
			t.Fatal(p, err)
		}
	}
	if _, err := act.call(t, "websites.icons", map[string]any{"sites": []string{"a.example"}}); err == nil || err.Code != ipc.CodeForbidden {
		t.Fatal(err)
	}

	// Only the kind of thing that went wrong is told.
	for cause, code := range map[error]string{
		websites.ErrClosed:   ipc.CodeBusy,
		websites.ErrSite:     ipc.CodeInvalid,
		websites.ErrFull:     ipc.CodeTooLarge,
		websites.ErrReadOnly: ipc.CodeIncompatible,
		errors.New(`open C:\Users\someone\sites.json: access denied`): ipc.CodeStorage,
	} {
		f.fail(cause)
		_, err := ui.call(t, "websites.update", map[string]any{"omit": "a.example"})
		if err == nil || err.Code != code {
			t.Fatal(cause, err)
		}
		if b, _ := json.Marshal(err); strings.Contains(string(b), "someone") {
			t.Fatal("told", string(b))
		}
	}
}
