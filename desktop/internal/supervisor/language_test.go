package supervisor

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/pause"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/strictjson"
)

var (
	inEnglish = lang.State{Choice: lang.English, Language: lang.EN}
	inChinese = lang.State{Choice: lang.Chinese, Language: lang.ZH}
)

// files are the contents of every file in dir.
func files(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, name := range []string{"settings.json", "categories.json", filepath.Join("state", settings.PauseEndFile)} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			out[name] = b
		}
	}
	return out
}

func sameFiles(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for name, x := range a {
		if !bytes.Equal(x, b[name]) {
			return false
		}
	}
	return true
}

// Another language changes what is said and nothing else: recording goes on
// in the same session, and nothing kept is touched.
func TestLanguageWhileRecording(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, false)
	r := newRig(t, dir, nil)
	d := r.deps()
	d.Language = lang.State{Choice: lang.System, Language: lang.ZH}
	r.run(d)
	defer func() { r.sup.Stop(); <-r.sup.Finished() }()
	before := r.waitPhase(Recording)
	if before.Language != lang.ZH || before.LanguageChoice != lang.System {
		t.Fatal(before.Language, before.LanguageChoice)
	}
	opens, starts, kept := r.opens.Load(), r.starts.Load(), files(t, dir)

	r.sup.SetLanguage(inEnglish)
	st := r.sup.Status()
	if st.Language != lang.EN || st.LanguageChoice != lang.English || st.StatusRev <= before.StatusRev {
		t.Fatal(st)
	}
	if st.Phase != Recording || st.CaptureRev != before.CaptureRev || st.SettingsRev != before.SettingsRev || st.Paused {
		t.Fatal("recording was touched", before, st)
	}
	if r.opens.Load() != opens || r.starts.Load() != starts || !sameFiles(files(t, dir), kept) {
		t.Fatal("the store, the source or a file was touched")
	}
}

// A pause keeps its end through a change of language, which only words it
// anew.
func TestLanguageWhilePaused(t *testing.T) {
	clk := newClock()
	r := pausingRun(t, "", clk)
	out := r.choose(pause.Tomorrow)
	before := r.is(Paused, "明天")
	kept, armed := files(t, r.dir), clk.armed()

	r.sup.SetLanguage(inEnglish)
	st := r.is(Paused, "tomorrow")
	if st.CaptureRev != out.CaptureRev || st.SettingsRev != before.SettingsRev || !slices.Equal(clk.armed(), armed) || !sameFiles(files(t, r.dir), kept) {
		t.Fatal("the pause was touched", before, st)
	}
	r.sup.SetLanguage(inChinese)
	r.is(Paused, "明天")

	// A pause without an end has nothing to word.
	if _, e := r.sup.SetPaused(false, r.sup.Status().CaptureRev); e != nil {
		t.Fatal(e)
	}
	r.waitPhase(Recording)
	if _, e := r.sup.SetPaused(true, r.sup.Status().CaptureRev); e != nil {
		t.Fatal(e)
	}
	r.waitPhase(Paused)
	r.sup.SetLanguage(inEnglish)
	r.is(Paused, "")
}

// An English page shows the five under their English names and sends back what
// it shows: that is no new name, and what is kept stays as it was.
func TestEnglishCategoryNames(t *testing.T) {
	l := newLab(t, "")
	l.grant()
	l.sup.SetLanguage(inEnglish)
	apply := func(c CategoryEdit) *ipc.Error {
		_, e := l.sup.SettingsUpdate(l.view().Rev, Patch{Category: &c})
		return e
	}
	// Recoloured, the name sent as shown.
	if e := apply(CategoryEdit{Action: "edit", ID: "Work", Name: "Work", Colour: "amber"}); e != nil {
		t.Fatal(e)
	}
	v := l.view()
	if v.Categories[0] != (settings.Category{ID: "Work", Name: "工作", Colour: "amber"}) || !v.AsShipped("Work") {
		t.Fatal(v.Categories)
	}
	// Removed and taken back.
	if e := apply(CategoryEdit{Action: "remove", ID: "Study"}); e != nil {
		t.Fatal(e)
	}
	at := 1
	if e := apply(CategoryEdit{Action: "add", ID: "Study", Name: "Study", Colour: "amber", At: &at}); e != nil {
		t.Fatal(e)
	}
	if v = l.view(); !v.AsShipped("Study") {
		t.Fatal(v.Categories)
	}
	// A name of the user's own stays theirs, in either language.
	if e := apply(CategoryEdit{Action: "edit", ID: "Other", Name: "Errands", Colour: "grey"}); e != nil {
		t.Fatal(e)
	}
	if v = l.view(); v.AsShipped("Other") || v.CategoryName(v.Categories[4], lang.ZH) != "Errands" {
		t.Fatal(v.Categories)
	}
	// Words an English page uses itself, and the name of another category.
	for _, name := range []string{"All", "Uncategorized", "Not recorded", "work"} {
		if e := apply(CategoryEdit{Action: "add", ID: "k00000001", Name: name, Colour: "lake"}); e == nil || e.Code != ipc.CodeInvalid {
			t.Fatal(name, e)
		}
	}
	// Chinese allows what it always has.
	l.sup.SetLanguage(inChinese)
	if e := apply(CategoryEdit{Action: "add", ID: "k00000001", Name: "All", Colour: "lake"}); e != nil {
		t.Fatal(e)
	}
	// Back in English a category that has such a name already keeps it, also
	// when it is only recoloured.
	l.sup.SetLanguage(inEnglish)
	if e := apply(CategoryEdit{Action: "edit", ID: "k00000001", Name: "All", Colour: "moss"}); e != nil {
		t.Fatal(e)
	}
	l.close()
}

func TestMadeUpNamesInEnglish(t *testing.T) {
	r := &registry{labels: map[string]string{"OMT-x": "Editor"}, language: func() lang.Lang { return lang.EN }}
	orphaned := "OMT-" + appid.Package("Example_Family!Photo", "").ID
	got := r.names([]activity.Target{{Kind: "app", Name: "editor"}, {Kind: "app", Name: orphaned}})
	if got["editor"] != "editor - old" || got[orphaned] != "Unnamed app "+orphaned[5:11] {
		t.Errorf("names = %q", got)
	}
}

// Taking a removal back puts back the name that was kept, by the rules of kept
// names: not as if it were typed into an English page now.
func TestARemovedCategoryIsRestoredAsItWasKept(t *testing.T) {
	l := newLab(t, "")
	l.grant()
	apply := func(c CategoryEdit) *ipc.Error {
		_, e := l.sup.SettingsUpdate(l.view().Rev, Patch{Category: &c})
		return e
	}
	// Both may be typed in Chinese: the English name of the first of the five
	// as the user's own word for it, and a word an English page uses.
	for _, c := range []CategoryEdit{
		{Action: "edit", ID: "Work", Name: "Work", Colour: "amber"},
		{Action: "add", ID: "k00000001", Name: "All", Colour: "lake"},
	} {
		if e := apply(c); e != nil {
			t.Fatal(e)
		}
	}
	kept := slices.Clone(l.view().Categories)
	l.sup.SetLanguage(inEnglish)
	for _, id := range []string{"Work", "k00000001", "Study"} {
		at := slices.IndexFunc(kept, func(c settings.Category) bool { return c.ID == id })
		was := kept[at]
		if e := apply(CategoryEdit{Action: "remove", ID: id}); e != nil {
			t.Fatal(id, e)
		}
		if e := apply(CategoryEdit{Action: "restore", ID: id, Name: was.Name, Colour: was.Colour, At: &at}); e != nil {
			t.Fatal(id, e)
		}
		if got := l.view().Categories; !slices.Equal(got, kept) {
			t.Fatal(id, got)
		}
	}
	// What is restored is checked like any stored name.
	if e := apply(CategoryEdit{Action: "remove", ID: "k00000001"}); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"", " x", "全部", "work", strings.Repeat("长", 21)} {
		if e := apply(CategoryEdit{Action: "restore", ID: "k00000001", Name: name, Colour: "lake"}); e == nil || e.Code != ipc.CodeInvalid {
			t.Fatal(name, e)
		}
	}
	l.close()
}

// An app is named when it is first recorded, in the language of that moment,
// and keeps the name: a change of language renames nothing and splits nothing.
func TestAppsAreNamedOnceInTheLanguageOfTheirFirstUse(t *testing.T) {
	l := newLab(t, "")
	l.grant()
	l.ids = map[uint32]appid.Identity{
		1: appid.Classic("notepad.exe", "Microsoft", "Notepad"),
		2: appid.Classic("explorer.exe", "Microsoft", "Windows"),
		3: appid.Package("Example!App", "Example.exe"),
	}
	l.runAt(0, repeat(1, 20))
	// Its name is stored before the language changes.
	for end := time.Now().Add(5 * time.Second); len(l.view().Apps) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not discovered")
		}
	}
	l.sup.SetLanguage(inEnglish)
	var order []uint32
	for _, pid := range []uint32{1, 2, 3} {
		order = append(order, repeat(pid, 20)...)
	}
	l.runAt(100, order)
	l = restart(t, l)
	d := l.read("2026-12-01")
	if len(l.view().Apps) != 3 || sum(d, "记事本") != 40 || sum(d, "File Explorer") != 20 || sum(d, "Example") != 20 {
		t.Fatalf("%+v %+v", l.view().Apps, d.Snapshot.AppsRanking)
	}
}

// A change as the page sends it is read by the strict decoder, which asks for
// every field of a record.
func TestAppChangeDecodesAsThePageSendsIt(t *testing.T) {
	var p Patch
	if err := strictjson.Decode([]byte(`{"change":{"action":"exclude","id":"","exe":"notepad.exe"}}`), &p); err != nil || p.Change == nil || p.Change.Exe != "notepad.exe" {
		t.Fatal(err, p.Change)
	}
}
