package appid

import (
	"strings"
	"testing"

	"ohmytai/desktop/internal/lang"
)

func TestPickerUsesSamePathFreeIdentity(t *testing.T) {
	for _, unsafe := range []string{"https://private.invalid/path", `C:\test\secret.doc`, "user@example.invalid", "a\nb", strings.Repeat("A", 257), "\uFFFD"} {
		c := SuggestChoice(Classic("Code.exe", "", ""), unsafe, lang.ZH)
		if c == nil || c.Name != "Visual Studio Code" || c.Category != "Work" || displayLabel(unsafe) != "" || productHint(unsafe, unsafe) != "" {
			t.Fatal("unsafe description accepted")
		}
	}
	for _, id := range []Identity{{}, Classic("host", "", ""), Classic("javaw.exe", "Example", "Program"), Classic("a/b.exe", "", "")} {
		if SuggestChoice(id, "", lang.ZH) != nil {
			t.Fatal("ambiguous selector")
		}
	}
	if productHint("Viewer", "Example") != "Viewer · Example" || productHint("Tool", "tool") != "Tool" ||
		productHint("C:\\private", "Example") != "Example" || productHint("Viewer", "https://example.invalid") != "Viewer" {
		t.Fatal("unexpected display hints")
	}
	bare := Package("Family!One", "")
	if got := SuggestChoice(bare, "", lang.ZH); got == nil || got.ID != Package("Family!One", "new.exe").ID || !strings.HasPrefix(got.Name, "商店应用 ") {
		t.Fatal("unresolvable package row", got)
	}
}

func TestMadeUpNamesAreInTheLanguageAsked(t *testing.T) {
	bare := Package("Family!One", "")
	for _, x := range []struct {
		l                                  lang.Lang
		notepad, explorer, settings, store string
	}{
		{lang.ZH, "记事本", "文件资源管理器", "系统设置", "商店应用 "},
		{lang.EN, "Notepad", "File Explorer", "Settings", "Store app "},
	} {
		for exe, want := range map[string]string{"notepad.exe": x.notepad, "explorer.exe": x.explorer, "systemsettings.exe": x.settings, "code.exe": "Visual Studio Code"} {
			if got, _ := Suggest(exe, x.l); got != want {
				t.Fatal(exe, got)
			}
		}
		for _, label := range []string{"", "()"} {
			if got := SuggestChoice(bare, label, x.l); got == nil || got.Name != x.store+bare.ID[1:7] {
				t.Fatal(label, got)
			}
		}
		// What an app calls itself is not translated.
		if got := SuggestChoice(bare, "画图", x.l); got == nil || got.Name != "画图" {
			t.Fatal(got)
		}
	}
	if en, _ := Suggest("().exe", lang.EN); en != "App" {
		t.Fatal(en)
	}
}
