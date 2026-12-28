package supervisor

import (
	"testing"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/settings"
)

func TestUnicodeLegacyChangesUseFilenameIdentity(t *testing.T) {
	s := authorizedScope()
	s.Mode = settings.Selected
	s.Consent.TextVersion = settings.LegacyConsentVersion
	s.Apps = []settings.App{
		{Exe: "ος-1.exe", Name: "ος-1", Category: "Work", Policy: "Standard", Source: "user"},
		{Exe: "ΟΣ-1.exe", Name: "ΟΣ-1", Category: "Study", Policy: "Standard", Source: "user"},
		{Exe: "İDEA-1.exe", Name: "Dotted", Category: "Other", Policy: "Standard", Source: "user"},
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	first := s.Apps[0]
	upper := s.Apps[1]
	if first.Key() == upper.Key() {
		t.Fatal("distinct legacy identities merged")
	}
	actions := []AppChange{
		{Action: "edit", Exe: upper.Exe, Name: "New", Category: "Other"},
		{Action: "exclude", Exe: "οσ-1.exe"},
		{Action: "restore", Exe: upper.Exe},
		{Action: "exclude", Exe: "idea-1.exe"},
	}
	for i, c := range actions {
		if !c.apply(&s, lang.ZH) || s.Validate() != nil {
			t.Fatalf("action %d refused", i)
		}
		if s.Apps[0] != first || s.Apps[1].Name != "New" || s.Apps[1].StorageKey() != upper.Name {
			t.Fatalf("legacy action %d targeted wrong item", i)
		}
		reg := newRegistry(s, nil, nil)
		for j, a := range s.Apps {
			got, ok := reg.lookup(appid.Classic(a.Exe, "", ""))
			excluded := i == 1 && j == 1 || i == 3 && j == 2
			if ok == excluded || got.Key() != a.Key() {
				t.Fatalf("action %d item %d admitted=%t", i, j, ok)
			}
		}
	}
}

func TestUnicodeChangedSpellingRechecksApproval(t *testing.T) {
	s := authorizedScope()
	s.Apps = []settings.App{{Exe: "ος-1.exe", Name: "Excluded", Category: "Work", Policy: "Exclude", Source: "user"}}
	calls := 0
	r := newRegistry(s, func(p appid.Process) (appid.Identity, appid.Locator) {
		calls++
		return appid.Classic(p.Exe, "", ""), p.Locator
	}, nil)
	f := collector.Foreground{Executable: "ΟΣ-1.exe"}
	f.PID, f.Born = 12, 7
	if key, rule := r.resolve(f); key == "" || rule.Policy != activity.Standard {
		t.Fatal("control not accepted")
	}
	r.resolve(f)
	if calls != 1 {
		t.Fatal("repeated spelling missed cache")
	}
	f.Executable = "ος-1.exe"
	if key, rule := r.resolve(f); calls != 2 || key != r.stopped || rule.Policy != activity.Exclude || len(r.pending) != 1 {
		t.Fatalf("exclusion skipped after spelling change, inspections=%d", calls)
	}
	// The original approval must not cover a name that cannot be confirmed.
	f.Executable = " "
	if key, _ := r.resolve(f); key != "" || len(r.pending) != 1 {
		t.Fatal("invalid identity accepted")
	}
}
