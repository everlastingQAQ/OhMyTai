package hostapi

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/supervisor"
)

// T-I11. Drive the permissions through actual in-memory frames, independently
// of Table and of the normal lifecycle tests. Invalid inputs keep allowed
// mutations side-effect-free and distinguish parameter validation from denial.
func TestAllMethodRolePhaseDecisions(t *testing.T) {
	phases := strings.Fields("starting consent_needed standby opening recording paused reconfiguring source_retry source_error storage_error recovery_needed config_error stopping")
	methods := strings.Fields("status.get zone.get ui.show ui.ready ui.status consent.grant settings.get settings.update apps.describe day.read days.read capture.setPaused notice.dismiss phase.retry")
	if len(methods) != len(Table) || len(phases) != len(All) {
		t.Fatal("contract changed")
	}
	allowed := func(m, ph string) bool {
		switch m {
		case "consent.grant":
			return ph == "consent_needed"
		case "settings.get":
			return ph != "starting" && ph != "standby" // never expose non-owner state
		case "apps.describe":
			return ph == "recording" || ph == "paused"
		case "settings.update":
			return slices.Contains([]string{"consent_needed", "recording", "paused", "config_error"}, ph)
		case "day.read", "days.read":
			return slices.Contains([]string{"recording", "paused", "source_retry", "source_error"}, ph)
		case "capture.setPaused":
			return ph == "recording" || ph == "paused"
		case "notice.dismiss":
			return ph != "starting" && ph != "standby" && ph != "stopping"
		case "phase.retry":
			return slices.Contains([]string{"source_error", "storage_error", "recovery_needed", "config_error"}, ph)
		}
		return true
	}
	// Exercise the phase table with a published, privacy-first snapshot.
	// Failed preparation is tested separately from later database errors.
	h := start(t, false, time.UTC)
	h.waitPhase(supervisor.ConsentNeeded)
	page := h.dial(ipc.RoleUI)
	n := 0
	for _, ph := range phases {
		h.sup.SetAux(func(s *supervisor.Status) { s.Phase = ph })
		for _, m := range methods {
			for _, role := range []string{ipc.RoleUI, ipc.RoleActivate} {
				c := page
				if role == ipc.RoleActivate {
					c = h.dial(role)
				}
				roleOK := m != "ui.show"
				if role == ipc.RoleActivate {
					roleOK = m == "ui.show" || m == "status.get"
				}
				var params any
				var want string
				switch {
				case !roleOK:
					want = ipc.CodeForbidden
				case !allowed(m, ph):
					want = ipc.CodeUnavailable
				case m == "ui.status":
					params = map[string]string{"webview2": "ok"}
				case m == "day.read" || m == "days.read" || m == "apps.describe" || m == "settings.update" || m == "consent.grant" || m == "capture.setPaused" || m == "notice.dismiss" || m == "phase.retry":
					want = ipc.CodeBadRequest
				}
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				raw, e := c.Call(ctx, m, params)
				cancel()
				if role == ipc.RoleActivate {
					c.Close()
				}
				got := ""
				if e != nil {
					got = e.Code
				}
				if want != got || want == ipc.CodeUnavailable && e.Extra["phase"] != ph {
					t.Fatalf("%s %s %s want=%q got=%+v", role, m, ph, want, e)
				}
				if m == "settings.get" && got == "" {
					var v supervisor.SettingsView
					if json.Unmarshal(raw, &v) != nil || v.Rev == 0 || v.Rev != v.Settings.Rev ||
						v.Settings.Version != 2 || !v.Settings.Paused || v.Settings.Consent.Granted || len(v.Settings.Apps) != 0 {
						t.Fatalf("invalid settings snapshot in %s", ph)
					}
				}
				if m == "ui.show" && role == ipc.RoleActivate && ph == "stopping" {
					var result struct{ Action string }
					if json.Unmarshal(raw, &result) != nil || result.Action != "stopping" {
						t.Fatal("activation during stop")
					}
				}
				n++
			}
		}
	}
	t.Logf("phases=%d methods=%d roles=2 decisions=%d, standby settings.get denied", len(phases), len(methods), n)
}
