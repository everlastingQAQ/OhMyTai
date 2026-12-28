package supervisor

import (
	"testing"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/settings"
)

// The programs a restore must not start to record: every identity the user's
// exclusions keep out now, whatever rows the backup holds, made by this
// program or by hand.
func TestRestoreNeverRecordsWhatIsExcluded(t *testing.T) {
	var programs []appid.Identity
	for _, exe := range []string{"notes.exe", "Notes.exe", "other.exe"} {
		programs = append(programs,
			appid.Classic(exe, "", ""), appid.Classic(exe, "NewCo", "Notes"), appid.Classic(exe, "OldCo", "Notes"),
			appid.Classic(exe, "NewCo", ""), appid.Classic(exe, "", "Notes"), appid.Package("Family!"+appid.Canonical(exe), exe))
	}
	row := func(i appid.Identity, name, policy, source string) settings.App {
		return settings.App{ID: i.ID, Exe: i.Exe, Name: name, Category: "Work", Policy: policy, Source: source}
	}
	legacy := func(exe, name, record, policy string) settings.App {
		return settings.App{Exe: exe, Name: name, Record: record, Category: "Work", Policy: policy, Source: "user"}
	}
	excluded := programs[1] // notes.exe by NewCo
	var currents, backups []settings.App
	for _, i := range programs[:6] {
		currents = append(currents, row(i, "Notes", "Exclude", "user"), row(i, "Notes", "Exclude", "catalog"))
	}
	currents = append(currents, legacy("notes.exe", "Notes", "", "Exclude"))
	for _, i := range programs {
		backups = append(backups, row(i, "Notes", "Standard", "user"), row(i, "Notes", "Standard", "catalog"),
			row(i, "Else", "Standard", "user"))
	}
	// Made by hand: another executable under the excluded identity, and rows
	// that claim its name or record key.
	forged := row(excluded, "Notes", "Standard", "user")
	forged.Exe = "other.exe"
	backups = append(backups, forged,
		legacy("notes.exe", "Notes", "", "Standard"),
		legacy("other.exe", "Notes", "", "Standard"),
		legacy("other.exe", "Claims", "OMT-"+excluded.ID, "Standard"),
		legacy("other.exe", "Claims", "Notes", "Standard"),
		legacy("other.exe", "OMT-"+excluded.ID, "", "Standard"))

	set := func(mode string, apps ...settings.App) settings.Settings {
		s := settings.Default()
		s.Mode, s.Apps, s.Rev = mode, apps, 3
		s.Consent = settings.Consent{Granted: true, At: "2026-03-01T00:00:00Z", TextVersion: settings.ConsentTextVersion}
		if err := s.Validate(); err != nil {
			t.Fatal(err, apps)
		}
		return s
	}
	merges := 0
	for _, now := range currents {
		current := set(settings.Automatic, now)
		before := newRegistry(current, nil, nil)
		for _, then := range backups {
			for _, mode := range []string{settings.Automatic, settings.Selected} {
				merged, err := settings.Restore(current, set(mode, then))
				if err != nil {
					t.Fatal(err, now, then)
				}
				merges++
				after := newRegistry(merged, nil, nil)
				for _, p := range programs {
					if a, ok := before.lookup(p); ok || a.Policy != "Exclude" {
						continue
					}
					if a, ok := after.lookup(p); ok {
						t.Fatalf("excluded %+v\nbackup %+v (%s)\nrecorded %+v as %s", now, then, mode, p, a.Name)
					}
				}
			}
		}
	}
	if merges == 0 {
		t.Fatal("nothing merged")
	}
}

// A packaged program is the same one whatever its executable is called: a row
// seen under one name and not chosen still holds when it turns up under a name
// that a chosen rule covers.
func TestRestoreKeepsAPackageNotChosen(t *testing.T) {
	id := appid.Package("Family!App", "old.exe")
	moved := appid.Package("Family!App", "notes.exe")
	rule := settings.App{Exe: "notes.exe", Name: "Notes", Category: "Work", Policy: "Standard", Source: "user"}
	set := func(apps ...settings.App) settings.Settings {
		s := settings.Default()
		s.Mode, s.Apps, s.Rev = settings.Selected, apps, 3
		s.Consent = settings.Consent{Granted: true, At: "2026-03-01T00:00:00Z", TextVersion: settings.ConsentTextVersion}
		if err := s.Validate(); err != nil {
			t.Fatal(err, apps)
		}
		return s
	}
	current := set(rule, settings.App{ID: id.ID, Exe: id.Exe, Name: "Seen", Category: "Work", Policy: "Standard", Source: "catalog"})
	merged, err := settings.Restore(current, set(rule))
	if err != nil {
		t.Fatal(err)
	}
	for when, s := range map[string]settings.Settings{"before": current, "after": merged} {
		if a, ok := newRegistry(s, nil, nil).lookup(moved); ok {
			t.Fatal(when, "recorded as", a.Name)
		}
	}
}

// With only the chosen apps recorded, a rule for every build of a name is
// chosen and one build of it is not. A backup without that build's row, or
// without any of it, must not let the rule take it in.
func TestRestoreKeepsWhatWasNotChosen(t *testing.T) {
	byName := appid.Classic("notes.exe", "", "")
	build := appid.Classic("notes.exe", "NewCo", "Notes")
	row := func(i appid.Identity, name, source string) settings.App {
		return settings.App{ID: i.ID, Exe: i.Exe, Name: name, Category: "Work", Policy: "Standard", Source: source}
	}
	rule := settings.App{Exe: "notes.exe", Name: "Notes", Category: "Work", Policy: "Standard", Source: "user"}
	set := func(mode string, apps ...settings.App) settings.Settings {
		s := settings.Default()
		s.Mode, s.Apps, s.Rev = mode, apps, 3
		s.Consent = settings.Consent{Granted: true, At: "2026-03-01T00:00:00Z", TextVersion: settings.ConsentTextVersion}
		if err := s.Validate(); err != nil {
			t.Fatal(err, apps)
		}
		return s
	}
	for name, chosen := range map[string]settings.App{"an earlier rule": rule, "a rule by identity": row(byName, "Notes", "user")} {
		current := set(settings.Selected, chosen, row(build, "Notes NewCo", "catalog"))
		if _, ok := newRegistry(current, nil, nil).lookup(build); ok {
			t.Fatal(name, "recorded before")
		}
		for _, mode := range []string{settings.Automatic, settings.Selected} {
			// The backup with the rule and nothing else, or with another row
			// that already has the build's name.
			namesake := row(appid.Classic("other.exe", "Else", "Other"), "Notes NewCo", "user")
			for _, apps := range [][]settings.App{{chosen}, {chosen, namesake}} {
				merged, err := settings.Restore(current, set(mode, apps...))
				if err != nil {
					t.Fatal(name, err)
				}
				after := newRegistry(merged, nil, nil)
				if a, ok := after.lookup(build); ok {
					t.Fatal(name, mode, "now recorded as", a.Name)
				}
				// The rule itself stays chosen.
				if _, ok := after.lookup(appid.Classic("notes.exe", "OtherCo", "Tool")); !ok {
					t.Fatal(name, mode, "the chosen rule was lost")
				}
			}
		}
	}
}
