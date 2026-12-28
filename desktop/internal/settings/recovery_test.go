package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDamagedPreferencesAreIsolated(t *testing.T) {
	dir := t.TempDir()
	st := &Store{Path: filepath.Join(dir, "settings.json"), Now: func() time.Time { return time.Unix(0, 0) }}
	if _, err := st.Save(valid()); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(st.Path)
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]string{}
	for _, tc := range []struct{ from, to string }{
		{`"paused": false,`, ``}, {`"paused": false`, `"paused": null`},
		{`"paused": false`, `"Paused": false`}, {`"paused": false`, `"paused": true, "paused": false`},
		{`"enabled": false`, `"enabled": false, "enabled": false`}, {`"autostart": false,`, ``},
		{`"granted": true,`, ``}, {`"domains": []`, `"domains": null`},
		{"2026-12-01T00:00:00Z", "bad"}, {"2026-12-01T00:00:00Z", "2026-12-01T00:00:00+24:00"},
		{`editor.exe`, `editor\ud800.exe`}, {`editor.exe`, `editor\udfff.exe`},
		{`"source": "user"`, `"source":"catalog"`}, {`"category": "Work",`, ``},
		{`"rev": 1`, `"rev": 9007199254740992`}, {`"version": 2`, `"version": 1`},
		{`"version": 2`, `"version": 2,"extra":0`}, {`"mode": "automatic",`, ``}, {`"id": "",`, ``}, {"", "}"}, {"", "[]"},
	} {
		bad := strings.Replace(string(original), tc.from, tc.to, 1)
		if tc.from == "" {
			bad = string(original) + tc.to
		}
		if bad == string(original) {
			t.Fatalf("fixture missing %q", tc.from)
		}
		if err := os.WriteFile(st.Path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		lr, err := st.Load()
		if err != nil || !lr.Reset || !lr.Settings.Paused || lr.Settings.Consent.Granted || lr.Settings.Autostart {
			t.Fatalf("corruption %q to %q: %+v %v", tc.from, tc.to, lr, err)
		}
		if _, ok := kept[lr.BadName]; ok {
			t.Fatal("backup collision")
		}
		kept[lr.BadName] = bad
	}
	for file, want := range kept {
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || string(b) != want {
			t.Fatalf("corrupt original not preserved %s", file)
		}
	}
}

func TestCatalogSaveCannotRenewConsent(t *testing.T) {
	for _, empty := range []bool{false, true} {
		s := valid()
		if empty {
			s.Mode = Selected
			s.Consent.TextVersion = LegacyConsentVersion
			s.Apps = nil
		} else {
			s.Consent.TextVersion = ConsentTextVersion - 1
		}
		st := &Store{Path: filepath.Join(t.TempDir(), "settings.json")}
		if _, err := st.Save(s); err != nil {
			t.Fatal(err)
		}
		lr, err := st.Load()
		if err != nil || !lr.Invalidated || lr.Settings.Consent.Granted || !lr.Settings.Paused {
			t.Fatal(lr, err)
		}
		lr.Settings.Apps = valid().Apps
		if _, err = st.Save(lr.Settings); err != nil {
			t.Fatal(err)
		}
		if lr, err = st.Load(); err != nil || lr.Settings.Consent.Granted || !lr.Settings.Paused {
			t.Fatal(lr, err)
		}
	}
}

func TestExitFaultsMustAgreeWithSuccess(t *testing.T) {
	state := State{Dir: t.TempDir()}
	normal := LastExit{Reason: "ok", At: "2026-12-01T00:00:00Z"}
	for _, tc := range []struct {
		name  string
		fault FaultCount
		class string
		pause bool
	}{
		{"close_failure", FaultCount{}, "close_failed", true},
		{"lost", FaultCount{Kind: "WriteLost", Count: 1, Seconds: 3}, "", true},
		{"pending", FaultCount{Kind: "WriteUnconfirmed", Count: 1, Seconds: 2}, "", true},
		{"source", FaultCount{Kind: "Source", Count: 1}, "", true},
		{"invalid_count", FaultCount{Kind: "Class", Class: "busy", Count: -1}, "busy", true},
		{"missing_class", FaultCount{Kind: "Class", Class: "busy", Count: 1}, "io", true},
		{"recovered_lock", FaultCount{Kind: "Class", Class: "busy", Count: 1}, "busy", false},
		{"recovered_commit", FaultCount{Kind: "Class", Class: "unknown", Count: 1}, "unknown", false},
	} {
		exit := normal
		exit.LastClass = tc.class
		if tc.fault.Kind != "" {
			exit.Faults = []FaultCount{tc.fault}
		}
		if err := state.WriteLastExit(exit); err != nil {
			t.Fatal(err)
		}
		if _, pause, _ := state.Recovery(); pause != tc.pause {
			t.Errorf("%s: pause=%v", tc.name, pause)
		}
	}
}

// A record older than the run marker is an earlier run's, left behind because
// it could not be moved or emptied.
func TestARecordOlderThanTheMarkerIsNotTheLastExit(t *testing.T) {
	state := State{Dir: t.TempDir()}
	old := LastExit{Code: 11, Reason: "source_failed", At: "2026-01-01T00:00:00Z", SettingsUnsaved: true}
	if err := errors.Join(state.WriteLastExit(old), state.WriteMarker(RunMarker{Since: "2026-01-02T00:00:00Z"})); err != nil {
		t.Fatal(err)
	}
	if last, unproven, unsaved := state.Recovery(); last != nil || !unproven || unsaved {
		t.Fatal(last, unproven, unsaved)
	}
	old.At = "2026-01-02T00:00:00Z" // written by the run the marker stands for
	if err := state.WriteLastExit(old); err != nil {
		t.Fatal(err)
	}
	if last, _, unsaved := state.Recovery(); last == nil || !unsaved {
		t.Fatal(last, unsaved)
	}
}

// What cannot be moved is emptied, so that it is not read as a record again.
func TestARecordThatCannotBeMovedIsEmptied(t *testing.T) {
	state := State{Dir: t.TempDir()}
	if err := errors.Join(state.WriteLastExit(LastExit{Reason: "ok", At: "2026-01-01T00:00:00Z"}),
		os.MkdirAll(filepath.Join(state.Dir, "previous-exit.json", "held"), 0o700)); err != nil {
		t.Fatal(err)
	}
	if state.SetAsideLastExit() == nil || state.ReadLastExit() != nil {
		t.Fatal("kept", state.ReadLastExit())
	}
}
