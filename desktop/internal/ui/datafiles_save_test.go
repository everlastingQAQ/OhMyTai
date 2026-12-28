package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAsKeepsOneExtension(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	for typed, want := range map[string]string{
		"a.otbak": "a.otbak", "a..otbak": "a.otbak", "a.otbak.otbak": "a.otbak", "a.otbak..otbak": "a.otbak",
		"a.OTBAK.otbak": "a.otbak", "a.b.otbak": "a.b.otbak", "a.txt": "a.txt", "a": "a", ".otbak": ".otbak",
		"..otbak": "..otbak",
	} {
		if got := saveAs(at(typed), ".otbak"); got != at(want) {
			t.Error(typed, "->", filepath.Base(got), "want", want)
		}
	}
	if saveAs("", ".otbak") != "" {
		t.Error("nothing picked")
	}
	// The dialog asked about the name it answered, not about the shorter one.
	for _, name := range []string{"held.otbak", "held (2).otbak"} {
		if err := os.WriteFile(at(name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := saveAs(at("held..otbak"), ".otbak"); got != at("held (3).otbak") {
		t.Error(got)
	}
	if got := saveAs(at("held.otbak"), ".otbak"); got != at("held.otbak") {
		t.Error("confirmed in the dialog", got)
	}
}
