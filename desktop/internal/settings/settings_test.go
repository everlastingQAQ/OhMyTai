package settings

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
)

func valid() Settings {
	s := Default()
	s.Consent = Consent{Granted: true, At: "2026-12-01T00:00:00Z", TextVersion: ConsentTextVersion}
	s.Paused = false
	s.Apps = []App{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
	return s
}

func TestDefaultIsPrivate(t *testing.T) {
	d := Default()
	if d.Consent.Granted || !d.Paused || d.Autostart || len(d.Apps) != 0 || d.Sites.Enabled {
		t.Fatalf("%+v", d)
	}
}

// ValidName agrees with the backend's rule (activity.Open refuses what it refuses).
func TestValidNameMatchesBackend(t *testing.T) {
	names := []string{"Editor", "Visual Studio Code", "C++ Builder", "my_app-2", "微信", "Ünïcødé", "Editor.exe", "a",
		"", " lead", "trail ", "two  spaces", "dot.name", "slash/x", "tab\tx", "emoji😀", strings.Repeat("a", 96), strings.Repeat("a", 97),
		strings.Repeat("é", 48), strings.Repeat("é", 49), ".exe", "x.EXE", "١٢٣"}
	for _, n := range names {
		st, err := activity.Open(":memory:", activity.Rules{Apps: map[string]activity.Rule{n: {Category: activity.Work}}})
		backendOK := err == nil
		if st != nil {
			_ = st.CloseContext(context.Background())
		}
		if got := ValidName(n); got != backendOK {
			t.Errorf("%q: ValidName=%v backend=%v (%v)", n, got, backendOK, err)
		}
	}
}

func TestValidate(t *testing.T) {
	cases := map[string]func(*Settings){
		"bad exe":        func(s *Settings) { s.Apps[0].Exe = `C:\x\editor.exe` },
		"not exe":        func(s *Settings) { s.Apps[0].Exe = "editor.bat" },
		"bad category":   func(s *Settings) { s.Apps[0].Category = "work" },
		"bad policy":     func(s *Settings) { s.Apps[0].Policy = "Never" },
		"duplicate exe":  func(s *Settings) { s.Apps = append(s.Apps, App{Exe: "EDITOR.exe", Name: "Other", Category: "Work"}) },
		"duplicate name": func(s *Settings) { s.Apps = append(s.Apps, App{Exe: "two.exe", Name: "editor", Category: "Work"}) },
	}
	for name, mut := range cases {
		s := valid()
		mut(&s)
		if err := s.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	s := valid()
	if err := s.Validate(); err != nil || s.Apps[0].Policy != "Standard" || s.Apps[0].Source != "user" {
		t.Fatalf("defaults %v %+v", err, s.Apps[0])
	}
}

func TestSaveLoadAtomicAndRev(t *testing.T) {
	dir := t.TempDir()
	st := &Store{Path: filepath.Join(dir, "settings.json")}
	r, err := st.Load()
	if err != nil || !r.Created || r.Settings.Consent.Granted {
		t.Fatal(r, err)
	}
	saved, err := st.Save(valid())
	if err != nil || saved.Rev != 1 {
		t.Fatal(saved.Rev, err)
	}
	saved2, err := st.Save(saved)
	if err != nil || saved2.Rev != 2 {
		t.Fatal(err)
	}
	r, err = st.Load()
	if err != nil || r.Reset || r.Settings.Rev != 2 || r.Settings.Apps[0].Name != "Editor" {
		t.Fatal(r, err)
	}
	// an invalid value is refused and the file is untouched
	bad := saved2
	bad.Apps = []App{{Exe: "x", Name: "", Category: "Work"}}
	if _, err := st.Save(bad); err == nil {
		t.Fatal("saved invalid settings")
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("temp files left: %v", ents)
	}
	// Public never carries consent.at
	b, _ := json.Marshal(r.Settings.Public())
	if strings.Contains(string(b), "2026-12-01T00:00:00Z") {
		t.Fatal(string(b))
	}
}

func TestCorruptFileIsKeptAndDefaultsApply(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(p, []byte(`{"version":1,"consent":{"granted":true},"bogus":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st := &Store{Path: p, Now: func() time.Time { return time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC) }}
	r, err := st.Load()
	if err != nil || !r.Reset || r.Settings.Consent.Granted || !r.Settings.Paused {
		t.Fatal(r, err)
	}
	if r.BadName != "settings.json.bad-20261201T080000Z" {
		t.Fatal(r.BadName)
	}
	if b, err := os.ReadFile(filepath.Join(dir, r.BadName)); err != nil || !strings.Contains(string(b), "bogus") {
		t.Fatal("original not kept byte for byte")
	}
}

func TestStateMarkerAndLastExit(t *testing.T) {
	s := State{Dir: filepath.Join(t.TempDir(), "state")}
	if s.MarkerPresent() || s.ReadLastExit() != nil {
		t.Fatal("fresh state")
	}
	if err := s.WriteMarker(RunMarker{Since: "x"}); err != nil || !s.MarkerPresent() {
		t.Fatal(err)
	}
	if err := s.WriteLastExit(LastExit{Code: 10, Reason: "write_failed", Lost: 3}); err != nil {
		t.Fatal(err)
	}
	if le := s.ReadLastExit(); le == nil || le.Code != 10 || le.Lost != 3 {
		t.Fatal(le)
	}
	if err := s.ClearMarker(); err != nil || s.MarkerPresent() {
		t.Fatal(err)
	}
}
