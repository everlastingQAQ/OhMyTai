package appid

import (
	"strings"
	"testing"
)

func TestPickerUsesSamePathFreeIdentity(t *testing.T) {
	for _, unsafe := range []string{"https://private.invalid/path", `C:\test\secret.doc`, "user@example.invalid", "a\nb", strings.Repeat("A", 257), "\uFFFD"} {
		c := SuggestChoice(Classic("Code.exe", "", ""), unsafe)
		if c == nil || c.Name != "Visual Studio Code" || c.Category != "Work" || displayLabel(unsafe) != "" || productHint(unsafe, unsafe) != "" {
			t.Fatal("unsafe description accepted")
		}
	}
	for _, id := range []Identity{{}, Classic("host", "", ""), Classic("javaw.exe", "Example", "Program"), Classic("a/b.exe", "", "")} {
		if SuggestChoice(id, "") != nil {
			t.Fatal("ambiguous selector")
		}
	}
	if productHint("Viewer", "Example") != "Viewer · Example" || productHint("Tool", "tool") != "Tool" ||
		productHint("C:\\private", "Example") != "Example" || productHint("Viewer", "https://example.invalid") != "Viewer" {
		t.Fatal("unexpected display hints")
	}
	bare := Package("Family!One", "")
	if got := SuggestChoice(bare, ""); got == nil || got.ID != Package("Family!One", "new.exe").ID || !strings.HasPrefix(got.Name, "商店应用 ") {
		t.Fatal("unresolvable package row", got)
	}
}
