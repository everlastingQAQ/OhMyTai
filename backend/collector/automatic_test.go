package collector

import (
	"ohmytai/backend/activity"
	"testing"
)

func TestAppOnlyResolver(t *testing.T) {
	s, err := activity.Open(":memory:", activity.Rules{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cfg := Config{Resolve: func(f Foreground) (string, activity.Rule) {
		if f.Executable == "editor.exe" {
			return "Editor", activity.Rule{Category: activity.Work}
		}
		return "", activity.Rule{}
	}}
	if _, err := compile(s, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Match(s, Foreground{Executable: "unknown.exe"}) != "" || cfg.Match(s, Foreground{Executable: "editor.exe"}) != "Editor" {
		t.Fatal("resolver")
	}
	if _, _, err := s.ForegroundPolicy("Editor", ""); err != nil {
		t.Fatal(err)
	}
	cfg.Sites = true
	if _, err := compile(s, cfg); err != ErrConfig {
		t.Fatal("sites allowed")
	}
	cfg.Sites = false
	cfg.Programs = []Program{{Executable: "editor.exe", App: "Editor"}}
	if _, err := compile(s, cfg); err != ErrConfig {
		t.Fatal("ambiguous fallback")
	}
}
