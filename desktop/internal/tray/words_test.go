package tray

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"ohmytai/desktop/internal/lang"
)

// views is every state there is something of its own to say about.
func views(l lang.Lang) (out []View) {
	states := []View{{Phase: "recording"}, {Phase: "paused"}, {Phase: "paused", Resumes: "23:59"}, {Phase: "consent_needed"}, {Phase: "standby"},
		{Phase: "starting"}, {Phase: "reconfiguring"}, {Phase: "source_retry"}, {Phase: "source_error"}, {Phase: "recovery_needed"}, {Phase: "config_error"},
		{Phase: "storage_error"}, {Phase: "storage_error", Code: "close_failed"}, {Phase: "storage_error", Code: "datadir"},
		{Phase: "stopping"}, {Phase: "stopping", Stop: "reads"}, {Phase: "stopping", Stop: "saving"}, {Phase: "stopping", Stop: "releasing"}, {Phase: "stopping", Stop: "failed"}}
	for _, v := range states {
		v.Language, v.WebView2OK = l, true
		out = append(out, v)
		for _, ok := range []bool{false, true} {
			w := v
			w.WebView2OK, w.UIStuck, w.UIKillID, w.UIDown, w.KeepStatus = ok, true, 1, true, true
			out = append(out, w)
		}
		w := v
		w.WebView2OK = false
		out = append(out, w)
	}
	return out
}

// Nothing of the icon or its window is cut off for being English, and nothing
// is left in Chinese.
func TestEnglishFits(t *testing.T) {
	for _, v := range views(lang.EN) {
		if v.Resumes != "" {
			if got := Label(v); got != "Paused until "+v.Resumes {
				t.Error(got)
			}
		}
		// The state itself is never cut.
		v.Today = "23 h 59 min"
		tip := Tooltip(v)
		if n := len(utf16.Encode([]rune(tip))); n > 127 || !strings.Contains(tip, Label(v)) || !strings.Contains(tip, "Today 23 h 59 min") {
			t.Errorf("%d: %q", n, tip)
		}
		full := v
		full.WriteBad, full.IPCFailed, full.ReadStalled, full.SettingsBad, full.AutoMismatch = true, true, true, true, true
		if n := len(utf16.Encode([]rune(Tooltip(full)))); n > 127 {
			t.Error(n, Tooltip(full))
		}
		all := []string{Label(v), StatusText(full)}
		for _, trayOK := range []bool{false, true} {
			buttons := StatusButtons(v, trayOK)
			for i, at := range PlaceButtons(buttons) {
				// Two rows are what the window has room for.
				if at.X+at.W > 450 || at.Y > 264 {
					t.Errorf("%s/%s: %q at %+v", v.Phase, v.Code, buttons[i].Text, at)
				}
				all = append(all, buttons[i].Text)
			}
		}
		for _, item := range MenuItems(v) {
			all = append(all, item.Text)
			for _, sub := range item.Sub {
				all = append(all, sub.Text)
			}
		}
		if i := slices.IndexFunc(all, func(s string) bool { return strings.ContainsFunc(s, func(r rune) bool { return r >= 0x2e80 }) }); i >= 0 {
			t.Errorf("Chinese in English: %q", all[i])
		}
	}
}
