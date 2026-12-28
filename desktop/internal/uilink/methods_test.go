package uilink_test

import (
	"slices"
	"testing"

	"ohmytai/desktop/internal/hostapi"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/uilink"
)

// A method the background offers the window but the window does not pass on is
// one the page cannot call, which tests over the pipe alone do not notice.
func TestThePageCanCallWhatTheWindowIsOffered(t *testing.T) {
	// The window's own: it takes a path from a dialog first, or asks by itself.
	own := []string{"data.backup", "data.export", "data.inspect", "ui.status", "ui.leaving"}
	for method, rule := range hostapi.Table {
		if slices.Contains(rule.Roles(), ipc.RoleUI) && !slices.Contains(own, method) && !uilink.PageMethods[method] {
			t.Errorf("%s is not passed on", method)
		}
	}
	for method := range uilink.PageMethods {
		if _, ok := hostapi.Table[method]; !ok {
			t.Errorf("%s is passed on to nobody", method)
		}
	}
}
