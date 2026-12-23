package ui

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

func TestAboutInfo(t *testing.T) {
	secretDir := `C:\Users\SecretUser\AppData\Local\OhMyTai`
	got := aboutInfo("0.2.0+0142e0c12345", secretDir)
	if got.Build != "0.2.0+0142e0c12345" {
		t.Fatalf("Build = %q", got.Build)
	}
	if !got.HasDataDir {
		t.Fatal("HasDataDir = false, want true")
	}
	wantOS := runtime.GOOS + "/" + runtime.GOARCH
	if got.OS != wantOS {
		t.Fatalf("OS = %q, want %q", got.OS, wantOS)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "SecretUser") || strings.Contains(string(raw), "AppData") {
		t.Fatalf("serialized AboutInfo leaked local path: %s", raw)
	}
	if fallback := aboutInfo("", ""); fallback.Build != "dev" || fallback.HasDataDir || fallback.OS != wantOS {
		t.Fatalf("empty build fallback = %+v", fallback)
	}
}

func TestResolveLinkAllowlist(t *testing.T) {
	cases := []struct {
		key  string
		want string
		ok   bool
	}{
		{"repo", "https://github.com/everlastingQAQ/OhMyTai", true},
		{"releases", "https://github.com/everlastingQAQ/OhMyTai/releases", true},
		{"", "", false},
		{"REPO", "", false},
		{"https://github.com/everlastingQAQ/OhMyTai", "", false},
		{"https://example.invalid", "", false},
		{"file:///C:/Windows/System32/cmd.exe", "", false},
		{"../releases", "", false},
	}
	for _, tc := range cases {
		got, ok := resolveLink(tc.key)
		if ok != tc.ok || got != tc.want {
			t.Errorf("resolveLink(%q) = (%q, %v), want (%q, %v)", tc.key, got, ok, tc.want, tc.ok)
		}
		if ok && !strings.HasPrefix(got, "https://") {
			t.Errorf("allowlisted URL for %q is not https: %q", tc.key, got)
		}
	}
}
