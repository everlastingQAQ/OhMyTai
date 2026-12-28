package supervisor

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/suggestfile"
	"ohmytai/desktop/internal/swap"
)

// unhurried is the rig with all the time a read needs. The names tests are
// about what is read, and a loaded machine under the race detector can use up
// the short budget of fast().
func (r *rig) unhurried() Deps {
	d := r.deps()
	d.T.ReadBudget, d.T.ReadStall, d.T.ReadShare = 10*time.Second, 20*time.Second, time.Minute
	return d
}

// Recording goes on while names are merged and put into categories: the same
// session, one unbroken stretch.
func TestMergingDoesNotInterruptRecording(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	s := r.run(r.unhurried())
	r.waitPhase(Recording)
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	sample := func(from, to int) {
		for i := from; i < to; i++ {
			tick := uint64(100000 + (i+1000)*1000)
			r.feed.in <- observe.Sample{At: at.Add(time.Duration(i) * time.Second), Tick: tick, Input: uint32(tick), App: "Editor"}
		}
	}
	total := func() int64 {
		got, e := s.ReadDays(t.Context(), "2026-12-02", "2026-12-02", 1)
		if e != nil {
			t.Fatal(e)
		}
		var n int64
		for _, day := range got.Days {
			for i := 2; i < len(day.Runs); i += 3 {
				n += day.Runs[i]
			}
		}
		return n
	}
	waitFor := func(n int64) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); total() < n; {
			if time.Now().After(deadline) {
				t.Fatal("recorded only", total(), "of", n)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	// Writes are made in batches: not every second is stored at once.
	sample(-1, 20)
	waitFor(10)
	before := s.Status()
	for i, p := range []NamesPatch{
		{Categorize: &CategorizeNames{Keys: []string{"Editor", "old one"}, Category: "Study"}},
		{Merge: &MergeNames{Head: "Editor", Names: []string{"old one"}}},
		{Split: &SplitNames{Head: "Editor"}},
	} {
		v, e := s.NamesRead(t.Context(), true)
		if e != nil {
			t.Fatal(e)
		}
		if _, e := s.local().NamesUpdate(v.Rev, v.NamesRev, p); e != nil {
			t.Fatal(i, e)
		}
		sample(20+i*10, 30+i*10)
		waitFor(int64(15 + i*10))
	}
	after := s.Status()
	if after.Phase != Recording || after.CaptureRev != before.CaptureRev || after.StoreGen != before.StoreGen || r.starts.Load() != 1 {
		t.Fatal("recording was restarted", before, after)
	}
	// Stopping stores what is left, of the samples taken in.
	for len(r.feed.in) > 0 {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
	st, err := activity.Open(filepath.Join(r.dir, "ohmytai.db"), activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}}})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	day, err := dayview.ReadDay(t.Context(), st, "2026-12-02", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if v := day.Snapshot.Unified; v.TotalSeconds != 49 || len(v.Timeline) != 1 {
		t.Fatal("a gap, a split or a lost second", v.TotalSeconds, v.Timeline)
	}
}

// A damaged file is kept aside and said; a newer one stays and is not written.
// Either way the program opens and records.
func TestUnusableNamesFile(t *testing.T) {
	for state, content := range map[string]string{appnames.StateReset: `{"version":1,`, appnames.StateNewer: `{"version":2}`} {
		t.Run(state, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeSettings(t, r.dir, false)
			path := filepath.Join(r.dir, appnames.FileName)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			s := r.run(r.unhurried())
			st := r.waitPhase(Recording)
			if st.Names != state || st.NamesRev == 0 {
				t.Fatal("not said", st.Names, st.NamesRev)
			}
			v, e := s.NamesRead(t.Context(), true)
			if e != nil || v.State != state {
				t.Fatal(v, e)
			}
			_, e = s.local().NamesUpdate(v.Rev, v.NamesRev, NamesPatch{Categorize: &CategorizeNames{Keys: []string{"old"}, Category: "Work"}})
			aside, _ := filepath.Glob(path + ".bad-*")
			now, err := os.ReadFile(path)
			if state == appnames.StateNewer {
				if e == nil || string(now) != content || len(aside) != 0 {
					t.Fatal("a newer file was touched", e, string(now), aside)
				}
			} else {
				if e != nil || len(aside) != 1 || err != nil {
					t.Fatal(e, aside, err)
				}
				if kept, _ := os.ReadFile(aside[0]); string(kept) != content {
					t.Fatal("kept", string(kept))
				}
			}
			if _, e := s.local().DismissNotice("names", 0, 0); e != nil || s.Status().Names != "" {
				t.Fatal("notice stays", e)
			}
			s.Stop()
			if _, ok := r.waitResult(5 * time.Second); !ok {
				t.Fatal("shutdown timeout")
			}
		})
	}
}

// A selection of rows and other names is in two files. A failure or a kill at
// any step of saving leaves all of the old state or all of the new one.
func TestCategoriesOfBothKindsAreSavedWhole(t *testing.T) {
	type state struct{ settings, categories, names, declined []byte }
	read := func(dir string) state {
		get := func(n string) []byte {
			b, err := os.ReadFile(filepath.Join(dir, n))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			return b
		}
		return state{get("settings.json"), get("categories.json"), get(appnames.FileName), get(suggestfile.FileName)}
	}
	same := func(a, b state) bool {
		return bytes.Equal(a.settings, b.settings) && bytes.Equal(a.categories, b.categories) && bytes.Equal(a.names, b.names) && bytes.Equal(a.declined, b.declined)
	}
	own := settings.Category{ID: "k0123abcd", Name: "读书", Colour: "teal"}
	// prepare has an app in a category of the user's own, so that all the
	// files take part, and the change that moves it and another name and turns
	// an offer down.
	prepare := func(t *testing.T) (string, *Supervisor, namesChange) {
		dir := t.TempDir()
		writeSettings(t, dir, true)
		store := &settings.Store{Path: filepath.Join(dir, "settings.json")}
		loaded, err := store.Load()
		if err != nil {
			t.Fatal(err)
		}
		set := loaded.Settings
		set.Categories = append(set.Categories, own)
		if set, err = store.Save(set); err != nil {
			t.Fatal(err)
		}
		names := appnames.New().Categorize([]string{"other"}, "Work")
		if _, err := (&appnames.Store{Path: filepath.Join(dir, appnames.FileName)}).Save(names); err != nil {
			t.Fatal(err)
		}
		s := New(Deps{Settings: store, T: fast()})
		change, ok := planNames(set, namesState{doc: names}, suggestState{}, nil, NamesPatch{Categorize: &CategorizeNames{Keys: []string{"Editor", "old"}, Category: own.ID}})
		if !ok || change.settings == nil || !change.docMoves {
			t.Fatal(change, ok)
		}
		declined, err := suggestfile.New().Decline("OMT-turned-down")
		if err != nil {
			t.Fatal(err)
		}
		change.sug = &declined
		return dir, s, change
	}
	dir, s, change := prepare(t)
	old := read(dir)
	var steps []string
	s.d.SwapFault = func(step string) error { steps = append(steps, step); return nil }
	if _, err := s.saveNames(change); err != nil {
		t.Fatal(err)
	}
	done := read(dir)
	if same(old, done) || bytes.Equal(old.names, done.names) || bytes.Equal(old.categories, done.categories) || done.declined == nil || len(steps) < 8 {
		t.Fatal("nothing to interrupt", steps)
	}

	check := func(label, dir string) {
		t.Helper()
		if err := (swap.Swapper{Dir: dir}).Resume(); err != nil {
			t.Fatal(label, err)
		}
		now := read(dir)
		if !same(now, old) && !same(now, done) {
			t.Fatalf("%s left a mix:\n%s\n%s\n%s\n%s", label, now.settings, now.categories, now.names, now.declined)
		}
	}
	for n := range steps {
		// The step fails.
		dir, s, change := prepare(t)
		i := 0
		s.d.SwapFault = func(string) error {
			if i++; i == n+1 {
				return errors.New("disk")
			}
			return nil
		}
		_, err := s.saveNames(change)
		if err == nil && !same(read(dir), done) {
			t.Fatal("a failure went unsaid at", steps[n])
		}
		check("failing "+steps[n], dir)

		// The process dies before the step.
		dir, s, change = prepare(t)
		i = 0
		s.d.SwapFault = func(string) error {
			if i++; i == n+1 {
				panic("killed")
			}
			return nil
		}
		func() {
			defer func() { _ = recover() }()
			_, _ = s.saveNames(change)
		}()
		check("killed before "+steps[n], dir)
	}
	if !slices.Contains(steps, "plan remove") {
		t.Fatal(steps)
	}
}

// A merged app is excluded as a whole: every recorded app among its names, in
// one save, and none of them is recorded afterwards.
func TestExcludingAMergedApp(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	store := &settings.Store{Path: filepath.Join(r.dir, "settings.json")}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	set := loaded.Settings
	set.Apps = append(set.Apps, settings.App{Exe: "editor2.exe", Name: "Editor 2", Category: "Work", Policy: "Standard", Source: "user"},
		settings.App{Exe: "chat.exe", Name: "Chat", Category: "Communication", Policy: "Standard", Source: "user"})
	if _, err := store.Save(set); err != nil {
		t.Fatal(err)
	}
	s := r.run(r.unhurried())
	r.waitPhase(Recording)
	v, e := s.NamesRead(t.Context(), true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := s.local().NamesUpdate(v.Rev, v.NamesRev, NamesPatch{Merge: &MergeNames{Head: "Editor", Names: []string{"Editor 2", "old editor"}}}); e != nil {
		t.Fatal(e)
	}
	policies := func() (out []string) {
		got, _ := s.SettingsGet()
		for _, a := range got.Settings.Apps {
			out = append(out, a.Name+" "+a.Policy)
		}
		return
	}
	do := func(action string, only ...string) {
		t.Helper()
		got, _ := s.SettingsGet()
		if _, e := s.local().SettingsUpdate(got.Rev, Patch{Group: &GroupChange{Action: action, Head: "Editor", Only: only}}); e != nil {
			t.Fatal(action, e)
		}
		r.waitPhase(Recording)
	}
	do("exclude")
	if got := policies(); !slices.Equal(got, []string{"Editor Exclude", "Editor 2 Exclude", "Chat Standard"}) {
		t.Fatal(got)
	}
	got, _ := s.SettingsGet()
	for _, a := range got.Settings.Apps {
		if a.Name != "Chat" && got.Settings.Allowed(a) {
			t.Fatal("still recorded", a.Name)
		}
	}
	// Nothing left to do is no change.
	if _, e := s.local().SettingsUpdate(got.Rev, Patch{Group: &GroupChange{Action: "exclude", Head: "Editor"}}); e == nil {
		t.Fatal("excluded twice")
	}
	do("restore", "Editor", "Editor 2")
	if got := policies(); !slices.Equal(got, []string{"Editor Standard", "Editor 2 Standard", "Chat Standard"}) {
		t.Fatal(got)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}
