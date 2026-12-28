package langfile

import (
	"os"
	"path/filepath"
	"testing"

	"ohmytai/desktop/internal/lang"
)

func TestSourceKeepsTheChoice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "language.json")
	s := Open(path, "en-US")
	if got := s.State(); got != (lang.State{Choice: lang.System, Language: lang.EN}) {
		t.Fatal(got)
	}
	if got, err := s.Set(lang.Chinese); err != nil || got != (lang.State{Choice: lang.Chinese, Language: lang.ZH}) {
		t.Fatal(got, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "{\"version\":1,\"language\":\"zh\"}\n" {
		t.Fatalf("%q %v", b, err)
	}
	// The next run, and whoever reads it once.
	if got := Open(path, "en-US").State(); got != (lang.State{Choice: lang.Chinese, Language: lang.ZH}) || At(path, "en-US") != lang.ZH {
		t.Fatal(got)
	}
	if got, err := s.Set(lang.System); err != nil || got != (lang.State{Choice: lang.System, Language: lang.EN}) || At(path, "zh-CN") != lang.ZH {
		t.Fatal(got, err)
	}
}

// A file that cannot be used means following the system.
func TestLoadWithoutAUsableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "language.json")
	for _, content := range []string{"", "{", "null", `{"version":2,"language":"en"}`, `{"version":1,"language":"fr"}`,
		`{"version":1,"language":"en","more":1}`, `{"version":1,"language":"en"}` + string(make([]byte, 300))} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := Load(path); got != lang.System {
			t.Errorf("%.40q: %q", content, got)
		}
	}
}

// What cannot be kept does not take effect.
func TestSetThatFails(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "gone", "language.json"), "zh-CN")
	if got, err := s.Set(lang.English); err == nil || got != (lang.State{Choice: lang.System, Language: lang.ZH}) {
		t.Fatal(got, err)
	}
	if got, err := s.Set("fr"); err == nil || got != (lang.State{Choice: lang.System, Language: lang.ZH}) {
		t.Fatal(got, err)
	}
}
