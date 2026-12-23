package supervisor

import (
	"slices"
	"testing"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
)

func TestBatchCategoriesAreAtomicAndPreservePolicy(t *testing.T) {
	l := newLab(t, "")
	l.waitPhase(ConsentNeeded)
	l.change(Patch{Apps: &[]AppPatch{{Exe: "A.exe", Name: "A", Category: "Study"}}})
	deny := appid.Classic("Denied.exe", "Acme", "D")
	edit := appid.Classic("Tool.exe", "Acme", "B")
	l.policy("exclude", deny)
	l.grant()
	l.ids = map[uint32]appid.Identity{1: edit, 2: deny}
	l.runAt(0, repeat(1, 60))
	l = restart(t, l)
	v := l.view()
	if len(v.Apps) != 3 {
		t.Fatal(v)
	}
	key := []string{"A.exe", deny.ID, edit.ID}
	for _, bad := range []CategoryChange{
		{nil, "Study"}, {[]string{"A.exe", "A.exe"}, "Work"}, {key, ""}, {key, "OtherSomething"},
		{[]string{"A.exe", "B.exe"}, "Work"}, {slices.Repeat(key, 171), "Work"},
	} {
		if _, e := l.sup.SettingsUpdate(v.Rev, Patch{Categories: &bad}); e == nil || e.Code != ipc.CodeInvalid {
			t.Fatal(bad, e)
		}
		if cur := l.view(); cur.Rev != v.Rev || !slices.Equal(cur.Apps, v.Apps) {
			t.Fatal("partial batch persisted")
		}
	}
	l.change(Patch{Categories: &CategoryChange{Keys: key, Category: "Work"}})
	if l.view().Rev != v.Rev+1 || l.starts.Load() != 1 || l.opens.Load() != 1 {
		t.Fatal("expected one save and no reconfiguration")
	}
	// The running session keeps the categories it started with.
	l = restart(t, l)
	l.ids = map[uint32]appid.Identity{1: edit, 2: deny}
	l.runAt(70, append(repeat(1, 60), repeat(2, 60)...))
	l = restart(t, l)
	a := l.view().Apps
	for i := range a {
		v.Apps[i].Category = "Work"
		if a[i] != v.Apps[i] {
			t.Fatal("unexpected user rule change", i)
		}
	}
	d := l.read("2026-12-01")
	if sum(d, "Tool") != 120 || d.Snapshot.Unified.CategorySeconds[activity.Other] != 60 || d.Snapshot.Unified.CategorySeconds[activity.Work] != 60 || d.Snapshot.Unified.TotalSeconds != 120 {
		t.Fatal("historical category rewritten or exclusion lost")
	}
	if !l.view().Allowed(settings.App{Policy: "Standard", Source: "catalog"}) {
		t.Fatal("scope changed")
	}
	l.close()
}

// Categories are a matter of the page alone: nothing that only concerns them
// reopens the Store, yet each change is one revision.
func TestOwnCategoriesNeverReopen(t *testing.T) {
	l := newLab(t, "")
	l.grant()
	tool, code := appid.Classic("Tool.exe", "Acme", "Tool"), appid.Classic("Code.exe", "Acme", "Code")
	l.ids = map[uint32]appid.Identity{1: tool}
	l.runAt(0, repeat(1, 60))
	l = restart(t, l)
	l.ids = map[uint32]appid.Identity{1: tool, 2: code}
	opens, starts := l.opens.Load(), l.starts.Load()
	apply := func(p Patch) settings.Settings {
		t.Helper()
		rev := l.view().Rev
		x, e := l.sup.SettingsUpdate(rev, p)
		if e != nil || x.Reconfiguring || x.Rev != rev+1 {
			t.Fatal(x, e)
		}
		return l.view()
	}
	edit := func(c CategoryEdit) settings.Settings {
		t.Helper()
		return apply(Patch{Category: &c})
	}
	at := func(n int) *int { return &n }
	const own = "k1a2b3c4d"
	v := edit(CategoryEdit{Action: "add", ID: own, Name: "写作", Colour: "moss", Apps: []string{tool.ID}, At: at(1)})
	if len(v.Categories) != 6 || v.Categories[1] != (settings.Category{ID: own, Name: "写作", Colour: "moss"}) || v.Apps[0].Category != own {
		t.Fatal(v)
	}
	v = edit(CategoryEdit{Action: "edit", ID: "Work", Name: "上班", Colour: "amber"})
	if v.Categories[0] != (settings.Category{ID: "Work", Name: "上班", Colour: "amber"}) || v.Apps[0].Category != own {
		t.Fatal(v)
	}
	v = apply(Patch{Categories: &CategoryChange{Keys: []string{tool.ID}, Category: "Study"}})
	v = apply(Patch{Change: &AppChange{Action: "edit", ID: tool.ID, Exe: tool.Exe, Name: v.Apps[0].Name, Category: own}})
	added := edit(CategoryEdit{Action: "add", ID: "k00000000", Name: "末", Colour: "grey"})
	if added.Categories[6].ID != "k00000000" {
		t.Fatal(added)
	}
	before := edit(CategoryEdit{Action: "remove", ID: "k00000000"})
	removed := edit(CategoryEdit{Action: "remove", ID: own})
	if len(removed.Categories) != 5 || removed.Apps[0].Category != settings.Uncategorized {
		t.Fatal(removed)
	}
	back := edit(CategoryEdit{Action: "add", ID: own, Name: "写作", Colour: "moss", Apps: []string{tool.ID}, At: at(1)})
	if !slices.Equal(back.Categories, before.Categories) || !slices.Equal(back.Apps, before.Apps) {
		t.Fatal("not taken back", back, before)
	}
	work := back.Categories[0]
	edit(CategoryEdit{Action: "remove", ID: "Work"})
	edit(CategoryEdit{Action: "add", ID: work.ID, Name: work.Name, Colour: work.Colour, At: at(0)})
	if !slices.Equal(l.view().Categories, back.Categories) {
		t.Fatal("built-in not taken back")
	}

	v = l.view()
	for _, bad := range []CategoryEdit{
		{Action: "add", ID: own, Name: "x", Colour: "ab"}, {Action: "add", ID: "Work", Name: "x", Colour: "ab"},
		{Action: "add", ID: "k00000001", Name: "x", Colour: "ab", At: at(-1)}, {Action: "add", ID: "k00000001", Name: "x", Colour: "ab", At: at(7)},
		{Action: "add", ID: "k00000001", Name: "x", Colour: "ab", Apps: []string{"nobody"}}, {Action: "add", ID: "k00000001", Name: "写作", Colour: "ab"},
		{Action: "add", ID: "k00000001", Colour: "ab"}, {Action: "edit", ID: "k00000001", Name: "x", Colour: "ab"},
		{Action: "edit", ID: own, Name: "x"}, {Action: "edit", ID: own, Name: "x", Colour: "ab", At: at(0)},
		{Action: "edit", ID: own, Name: "x", Colour: "ab", Apps: []string{}}, {Action: "remove", ID: "k00000001"},
		{Action: "remove", ID: own, Name: "写作"}, {Action: "remove", ID: own, At: at(1)}, {Action: "drop", ID: own},
	} {
		if _, e := l.sup.SettingsUpdate(v.Rev, Patch{Category: &bad}); e == nil || e.Code != ipc.CodeInvalid {
			t.Fatal(bad, e)
		}
	}
	if _, e := l.sup.SettingsUpdate(v.Rev-1, Patch{Category: &CategoryEdit{Action: "remove", ID: own}}); e == nil || e.Code != ipc.CodeConflict {
		t.Fatal(e)
	}
	if cur := l.view(); cur.Rev != v.Rev || !slices.Equal(cur.Apps, v.Apps) || !slices.Equal(cur.Categories, v.Categories) {
		t.Fatal("refused but changed")
	}

	// The running session still suggests Work for an app found now.
	kept := edit(CategoryEdit{Action: "remove", ID: "Work"}).Categories
	if l.opens.Load() != opens || l.starts.Load() != starts {
		t.Fatal("reopened")
	}
	l.runAt(70, repeat(2, 60))
	l.pause(true) // a command returns only after the discovery before it is saved
	l = restart(t, l)
	v = l.view()
	if len(v.Apps) != 2 || v.Apps[0].Category != own || v.Apps[1].Category != settings.Uncategorized || !slices.Equal(v.Categories, kept) ||
		l.sup.Status().Settings != "ok" {
		t.Fatal("restart or suggestion", v, l.sup.Status())
	}
	l.pause(false)

	// So does a row the page adds, and a new name reopens as before.
	l.policy("exclude", appid.Classic("devenv.exe", "Acme", "IDE"))
	if got := l.view().Apps[2].Category; got != settings.Uncategorized {
		t.Fatal(got)
	}
	opens = l.opens.Load()
	x, e := l.sup.SettingsUpdate(l.view().Rev, Patch{Change: &AppChange{Action: "edit", ID: tool.ID, Exe: tool.Exe, Name: "改名", Category: own}})
	if e != nil || !x.Reconfiguring {
		t.Fatal(x, e)
	}
	l.waitPhase(Recording)
	if l.opens.Load() != opens+1 {
		t.Fatal("rename did not reopen")
	}
	l.close()
}
