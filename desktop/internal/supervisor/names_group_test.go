package supervisor

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/settings"
)

// Taking back the exclusion of a merged app gives each of its apps what it had:
// one left out before stays out, and one never chosen is not chosen by it.
func TestTakingBackTheExclusionOfAMergedApp(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	store := &settings.Store{Path: filepath.Join(r.dir, "settings.json")}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	set := loaded.Settings
	set.Mode = settings.Selected
	set.Apps = []settings.App{
		{Exe: "editor.exe", Name: "Editor", Category: "Work", Policy: "Standard", Source: "user"},
		{Exe: "old.exe", Name: "Left out", Category: "Work", Policy: "Exclude", Source: "user"},
		{ID: "p0123456789abcdef0123456789abcdef", Exe: "new.exe", Name: "Never chosen", Category: "Work", Policy: "Standard", Source: "catalog"},
	}
	if _, err := store.Save(set); err != nil {
		t.Fatal(err)
	}
	s := r.run(r.unhurried())
	r.waitPhase(Recording)
	defer func() { s.Stop(); r.waitResult(5 * time.Second) }()
	v, e := s.NamesRead(t.Context(), true)
	if e != nil {
		t.Fatal(e)
	}
	keys := []string{set.Apps[1].StorageKey(), set.Apps[2].StorageKey()}
	if _, e := s.local().NamesUpdate(v.Rev, v.NamesRev, NamesPatch{Merge: &MergeNames{Head: "Editor", Names: keys}}); e != nil {
		t.Fatal(e)
	}
	rows := func() []settings.App { got, _ := s.SettingsGet(); return got.Settings.Apps }
	before := rows()
	update := func(g GroupChange) bool {
		t.Helper()
		got, _ := s.SettingsGet()
		_, e := s.local().SettingsUpdate(got.Rev, Patch{Group: &g})
		if e == nil {
			r.waitPhase(Recording)
		}
		return e == nil
	}
	if !update(GroupChange{Action: "exclude", Head: "Editor"}) {
		t.Fatal("not excluded")
	}
	for name, bad := range map[string]GroupChange{
		"nobody named":        {Action: "unexclude", Head: "Editor"},
		"not of this app":     {Action: "unexclude", Head: "Editor", Only: []string{"elsewhere"}},
		"named twice":         {Action: "unexclude", Head: "Editor", Only: []string{"Editor", "Editor"}},
		"names on an exclude": {Action: "exclude", Head: "Editor", Only: []string{"Editor"}},
		"restore of all":      {Action: "restore", Head: "Editor"},
		"select of all":       {Action: "select", Head: "Editor"},
	} {
		if update(bad) {
			t.Fatal("accepted", name)
		}
	}
	if !update(GroupChange{Action: "unexclude", Head: "Editor", Only: []string{"Editor", set.Apps[2].StorageKey()}}) {
		t.Fatal("not taken back")
	}
	if got := rows(); !slices.Equal(got, before) {
		t.Fatal(got, "was", before)
	}
	// Recording again is for the apps that were named, not for all left out.
	if !update(GroupChange{Action: "exclude", Head: "Editor"}) || !update(GroupChange{Action: "restore", Head: "Editor", Only: []string{keys[0]}}) {
		t.Fatal("not restored")
	}
	if got := rows(); got[0].Policy != "Exclude" || got[1].Policy != "Standard" || got[2].Policy != "Exclude" {
		t.Fatal("more than was named", got)
	}
}

// The list says which merged apps taking one apart gives back.
func TestNamesListSaysWhatComesBack(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	s := r.run(r.unhurried())
	r.waitPhase(Paused)
	defer func() { s.Stop(); r.waitResult(5 * time.Second) }()
	for _, p := range []NamesPatch{
		{Merge: &MergeNames{Head: "old chrome", Names: []string{"old notes"}}},
		{Merge: &MergeNames{Head: "Editor", Names: []string{"old chrome"}}},
	} {
		v, e := s.NamesRead(t.Context(), true)
		if e != nil {
			t.Fatal(e)
		}
		if _, e := s.local().NamesUpdate(v.Rev, v.NamesRev, p); e != nil {
			t.Fatal(e)
		}
	}
	v, e := s.NamesRead(t.Context(), true)
	if e != nil || len(v.Apps) != 1 || len(v.Apps[0].Earlier) != 1 || !slices.Equal(v.Apps[0].Earlier[0], []string{"old chrome", "old notes"}) {
		t.Fatal(v.Apps, e)
	}
}

// A save of names.json that fails after the new file took its place counts as
// made: what the program holds is what is on disk. One that fails before is not.
func TestNamesSaveThatIsNotConfirmed(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	d := r.unhurried()
	renamed := true
	d.NamesWrite = func(path string, data []byte) error {
		if renamed {
			if err := settings.WriteAtomic(path, data); err != nil {
				return err
			}
		}
		return errors.New("the folder was not confirmed")
	}
	s := r.run(d)
	r.waitPhase(Paused)
	defer func() { s.Stop(); r.waitResult(5 * time.Second) }()
	sort := func(category string) (NamesView, bool) {
		t.Helper()
		v, e := s.NamesRead(t.Context(), true)
		if e != nil {
			t.Fatal(e)
		}
		_, failed := s.local().NamesUpdate(v.Rev, v.NamesRev, NamesPatch{Categorize: &CategorizeNames{Keys: []string{"old one"}, Category: category}})
		if v, e = s.NamesRead(t.Context(), true); e != nil {
			t.Fatal(e)
		}
		return v, failed == nil
	}
	onDisk := func() string {
		doc, _ := (&appnames.Store{Path: filepath.Join(r.dir, appnames.FileName)}).Load()
		return doc.Names["old one"]
	}
	sorted := func(v NamesView, category string) bool {
		return slices.ContainsFunc(v.Apps, func(a AppName) bool { return a.Key == "old one" && a.Category == category })
	}
	if v, made := sort("Work"); !made || onDisk() != "Work" || !sorted(v, "Work") {
		t.Fatal(made, onDisk(), v.Apps)
	}
	renamed = false
	if v, made := sort("Study"); made || onDisk() != "Work" || !sorted(v, "Work") {
		t.Fatal(made, onDisk(), v.Apps)
	}
}
