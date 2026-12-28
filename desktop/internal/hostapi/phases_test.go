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
	methods := strings.Fields("status.get zone.get ui.show ui.ready ui.status ui.leaving consent.grant settings.get settings.update apps.describe day.read days.read names.read names.update suggestions.read corrections.read corrections.update capture.setPaused notice.dismiss phase.retry data.status data.backup data.export data.inspect data.restore data.discard websites.get websites.update websites.icons language.set")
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
		case "websites.get", "websites.icons":
			return ph != "starting" && ph != "standby" && ph != "stopping"
		case "websites.update":
			return slices.Contains([]string{"consent_needed", "recording", "paused", "source_retry", "source_error"}, ph)
		case "language.set":
			return slices.Contains([]string{"consent_needed", "recording", "paused", "source_retry", "source_error", "config_error"}, ph)
		case "settings.update":
			return slices.Contains([]string{"consent_needed", "recording", "paused", "config_error"}, ph)
		case "day.read", "days.read", "names.read", "suggestions.read", "corrections.read":
			return slices.Contains([]string{"recording", "paused", "source_retry", "source_error"}, ph)
		case "capture.setPaused", "names.update", "corrections.update":
			return ph == "recording" || ph == "paused"
		case "notice.dismiss":
			return ph != "starting" && ph != "standby" && ph != "stopping"
		case "phase.retry":
			return slices.Contains([]string{"source_error", "storage_error", "recovery_needed", "config_error"}, ph)
		case "data.backup", "data.export":
			return slices.Contains([]string{"recording", "paused", "source_retry", "source_error"}, ph)
		case "data.inspect", "data.restore":
			// Restoring into a new installation comes before consent. On the
			// error pages it depends on what is wrong, which the phase alone
			// does not say: see below.
			return slices.Contains([]string{"consent_needed", "recording", "paused", "source_retry", "source_error"}, ph)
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
				case m == "ui.leaving":
					params = map[string]uint64{"ask": 1}
				// Nor has it a link to an extension: websites_test.go does.
				case strings.HasPrefix(m, "websites."):
					want = ipc.CodeIncompatible
				// Nothing to choose, and this host has no store to list from.
				case m == "corrections.read" || m == "suggestions.read":
					want = ipc.CodeUnavailable
				// This host runs no data jobs: data_test.go does.
				case strings.HasPrefix(m, "data.") || m == "day.read" || m == "days.read" || m == "names.read" || m == "names.update" || m == "corrections.update" || m == "apps.describe" || m == "settings.update" || m == "consent.grant" || m == "capture.setPaused" || m == "notice.dismiss" || m == "phase.retry" || m == "language.set": // no choice in it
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
	// Where the data may be what is wrong, a restore is offered; not where a
	// restore could not be safe.
	for ph, codes := range map[string]map[string]bool{
		"recovery_needed": {"recovery_needed": true, "replaced": true, "newer": false, "": false},
		"storage_error": {"storage": true, "write": true, "disk_full": true, "close_failed": false, "datadir": false,
			"swap": false, "settings_io": false, "lock": false, "marker": false, "": false},
	} {
		for code, offered := range codes {
			h.sup.SetAux(func(s *supervisor.Status) { s.Phase, s.Code = ph, code })
			for _, m := range []string{"data.inspect", "data.restore"} {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_, e := page.Call(ctx, m, nil)
				cancel()
				want := ipc.CodeUnavailable
				if offered {
					want = ipc.CodeBadRequest // permitted; no data jobs here
				}
				if e == nil || e.Code != want {
					t.Fatal(m, ph, code, e)
				}
				n++
			}
		}
	}
	t.Logf("phases=%d methods=%d roles=2 decisions=%d, standby settings.get denied", len(phases), len(methods), n)
}
