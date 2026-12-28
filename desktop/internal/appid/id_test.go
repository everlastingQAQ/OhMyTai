package appid

import (
	"strings"
	"testing"

	"ohmytai/desktop/internal/lang"
)

func TestStableAndWeakIdentities(t *testing.T) {
	a := Classic("App.exe", "Acme", "Editor")
	for _, b := range []Identity{a, Classic("APP.EXE", " acme ", "EDITOR")} {
		if !b.Valid() || b.ID != a.ID {
			t.Fatal(b)
		}
	}
	cases := []Identity{Classic("App.exe", "Acme", "Other"), Classic("App.exe", "Else", "Editor"), Classic("Other.exe", "Acme", "Editor"),
		Classic("App.exe", "Acme", ""), Classic("App.exe", "", "Editor"), Classic("app.exe", "", ""),
		Package("family!One", "app.exe"), Package("family!Two", "app.exe")}
	seen := map[string]bool{a.ID: true}
	for _, b := range cases {
		if !b.Valid() || seen[b.ID] {
			t.Fatal(b)
		}
		seen[b.ID] = true
	}
	if Package("family!One", "new.exe").ID != cases[6].ID {
		t.Fatal("package path or exe entered key")
	}
	for _, bad := range []Identity{Classic("C:\\private\\App.exe", "", ""), Package("https://example.test/", ""), {ID: "x" + strings.Repeat("0", 32), Exe: "app.exe"}} {
		if bad.Valid() {
			t.Fatal("unsafe identity")
		}
	}
	for _, test := range []struct{ exe, name, category string }{{"Code.exe", "Visual Studio Code", "Work"}, {"WECHAT.EXE", "微信", "Communication"}, {"portable.app.exe", "portable app", "Uncategorized"}, {"MyCode.exe", "MyCode", "Uncategorized"}} {
		if n, c := Suggest(test.exe, lang.ZH); n != test.name || c != test.category {
			t.Error(test, n, c)
		}
	}
}

func TestSystemShell(t *testing.T) {
	for _, exe := range []string{
		"SearchHost.exe", "searchhost.exe", "SEARCHHOST.EXE",
		`C:\Windows\SystemApps\Search\SearchHost.exe`,
		"ShellExperienceHost.exe", "ShellHost.exe",
		"StartMenuExperienceHost.exe", "OpenWith.exe",
		"PickerHost.exe", "LockApp.exe",
	} {
		if !SystemShell(exe) {
			t.Errorf("SystemShell(%q) = false, want true", exe)
		}
	}
	for _, exe := range []string{
		"", "explorer.exe", "Explorer.EXE", "SystemSettings.exe",
		"Taskmgr.exe", "Code.exe", "chrome.exe", "notsearchhost.exe",
	} {
		if SystemShell(exe) {
			t.Errorf("SystemShell(%q) = true, want false", exe)
		}
	}
}
