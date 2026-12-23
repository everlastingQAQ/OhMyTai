package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateV1NeverExpandsScope(t *testing.T) {
	source := `{"version":1,"rev":9,"consent":{"granted":true,"at":"2026-12-01T00:00:00Z","textVersion":2},"paused":true,"autostart":true,"sites":{"enabled":false},"apps":[{"exe":"one.exe","name":"私有别名","category":"Study","policy":"Standard","source":"user"}],"domains":[]}`
	for _, paused := range []bool{false, true} {
		st := Store{Path: filepath.Join(t.TempDir(), "settings.json")}
		data := source
		if !paused {
			data = strings.Replace(data, `"paused":true`, `"paused":false`, 1)
		}
		if err := os.WriteFile(st.Path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		first, err := st.Load()
		if err != nil || !first.Migrated || first.Reset || first.Settings.Mode != Selected || !first.Settings.Authorized() ||
			first.Settings.Paused != paused || !first.Settings.Autostart || first.Settings.Rev != 9 ||
			len(first.Settings.Apps) != 1 || first.Settings.Apps[0].Name != "私有别名" || first.Settings.Apps[0].Category != "Study" {
			t.Fatal(err, first)
		}
		saved, err := st.Save(first.Settings)
		if err != nil || saved.Rev != 10 {
			t.Fatal(err, saved)
		}
		next, err := st.Load()
		if err != nil || next.Migrated || !next.Settings.Authorized() || next.Settings.Paused != paused {
			t.Fatal(err, next)
		}
		next.Settings.Mode = Automatic
		if next.Settings.Authorized() {
			t.Fatal("legacy grant widened")
		}
		if _, err := st.Save(next.Settings); err != nil {
			t.Fatal(err)
		}
		last, err := st.Load()
		if err != nil || !last.Invalidated || last.Settings.Consent.Granted || !last.Settings.Paused {
			t.Fatal(err, last)
		}
	}
}

func TestAutomaticEmptyRequiresCurrentGrant(t *testing.T) {
	st := Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	s := Default()
	if s.Authorized() || !s.CanStart() || !s.Paused || s.Mode != Automatic {
		t.Fatal(s)
	}
	s.Consent = Consent{Granted: true, TextVersion: ConsentTextVersion, At: "2026-12-01T00:00:00Z"}
	s.Paused = false
	if _, err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	got, err := st.Load()
	if err != nil || got.Settings.Paused || !got.Settings.Authorized() || len(got.Settings.Apps) != 0 {
		t.Fatal(err, got)
	}
}
