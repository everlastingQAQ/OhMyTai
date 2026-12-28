package programs

import (
	"slices"
	"strings"
	"testing"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/settings"
)

// Names that more than one program uses, or that say nothing.
var ambiguous = []string{"app.exe", "main.exe", "launcher.exe", "launch.exe", "setup.exe", "update.exe", "updater.exe", "client.exe",
	"start.exe", "run.exe", "game.exe", "player.exe", "studio.exe", "helper.exe", "service.exe", "uninstall.exe"}

var browsers = []string{"chrome.exe", "msedge.exe", "firefox.exe", "iexplore.exe", "opera.exe", "brave.exe", "vivaldi.exe", "thorium.exe",
	"360se.exe", "360chrome.exe", "360chromex.exe", "qqbrowser.exe", "sogouexplorer.exe", "maxthon.exe", "2345explorer.exe", "liebao.exe", "ucbrowser.exe"}

func TestTableHoldsItsForm(t *testing.T) {
	seen := map[string]bool{}
	entries := parse(table)
	for _, e := range entries {
		if !settings.ValidCategoryID(e.category) {
			t.Errorf("%s: category %q", e.exe, e.category)
		}
		// Exactly what a row's executable is compared as, and a file name a row can have.
		if e.exe != appid.Canonical(e.exe) || !appid.ValidExe(e.exe) {
			t.Errorf("%q is not a plain executable name in lower case", e.exe)
		}
		if strings.TrimSpace(e.source) == "" || strings.Contains(e.source, "\t") {
			t.Errorf("%s: no source", e.exe)
		}
		if seen[e.exe] {
			t.Errorf("%s: listed twice", e.exe)
		}
		seen[e.exe] = true
		if appid.SharedHost(e.exe) || appid.SystemShell(e.exe) || slices.Contains(ambiguous, e.exe) {
			t.Errorf("%s: says nothing about which program it is", e.exe)
		}
		if slices.Contains(browsers, e.exe) {
			t.Errorf("%s: a browser belongs in no category", e.exe)
		}
		// Those given a category at first use are theirs: a 未分类 one of
		// them is somebody's doing, and two tables could disagree.
		if _, category := appid.Suggest(e.exe, lang.ZH); category != "Uncategorized" {
			t.Errorf("%s: appid gives it a category already", e.exe)
		}
	}
	if len(entries) != len(byExe) || len(entries) < 200 {
		t.Fatalf("%d lines, %d programs", len(entries), len(byExe))
	}
}

func TestCategory(t *testing.T) {
	for exe, want := range map[string]string{"SumatraPDF.exe": "Study", " wemeetapp.exe ": "Communication", "哔哩哔哩.exe": "Entertainment",
		"acad.exe": "Work", "7zFM.exe": "Other", "launcher.exe": "", "chrome.exe": "", "code.exe": "", "": ""} {
		got, ok := Category(exe)
		if got != want || ok != (want != "") {
			t.Errorf("Category(%q) = %q, %v", exe, got, ok)
		}
	}
}

// An app found by itself is called what the settings page calls it, begins in
// no category and is offered one.
func TestNamedAndOffered(t *testing.T) {
	for exe, want := range map[string][2]string{
		"WeMeetApp.exe": {"腾讯会议", "Communication"}, "QQLive.exe": {"腾讯视频", "Entertainment"},
		"PotPlayerMini64.exe": {"PotPlayer", "Entertainment"}, "PotPlayerMini.exe": {"PotPlayer", "Entertainment"},
		"PotPlayer64.exe": {"PotPlayer", "Entertainment"}, "PotPlayer.exe": {"PotPlayer", "Entertainment"},
	} {
		name, begins := appid.Suggest(exe, lang.ZH)
		offered, ok := Category(exe)
		if name != want[0] || begins != "Uncategorized" || !ok || offered != want[1] {
			t.Errorf("%s: %q in %q, offered %q, %v", exe, name, begins, offered, ok)
		}
	}
}
