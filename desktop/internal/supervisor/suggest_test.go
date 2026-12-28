package supervisor

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/suggestfile"
)

// program is a row as it is made for a program found by its executable.
func program(exe, name, category string) settings.App {
	return settings.App{ID: appid.Classic(exe, "", "").ID, Exe: exe, Name: name, Category: category, Policy: "Standard", Source: "catalog"}
}

func keyOf(exe string) string { return program(exe, "", "").StorageKey() }

// The programs of these tests: three that are in none and known to the table,
// and one of every kind that must be left alone.
func suggestRows() []settings.App {
	out := program("acad.exe", "AutoCAD", settings.Uncategorized)
	out.Policy = "Exclude"
	return []settings.App{
		program("sumatrapdf.exe", "SumatraPDF", settings.Uncategorized),
		program("wemeetapp.exe", "腾讯会议", settings.Uncategorized),
		program("potplayermini64.exe", "PotPlayer", settings.Uncategorized),
		out,
		program("blender.exe", "Blender", "Work"),
		program("xmind.exe", "XMind", settings.Uncategorized), // was in one, its records say
		program("unheard.exe", "unheard", settings.Uncategorized),
	}
}

func TestOffers(t *testing.T) {
	sumatra, wemeet, player, xmind, fox := keyOf("sumatrapdf.exe"), keyOf("wemeetapp.exe"), keyOf("potplayermini64.exe"), keyOf("xmind.exe"), keyOf("foxmail.exe")
	three := map[string]offer{sumatra: {"Study", true}, wemeet: {"Communication", true}, player: {"Entertainment", true}}
	totals := map[activity.AppKey]int64{
		{App: sumatra, Category: activity.Other}:    60,
		{App: xmind, Category: activity.Study}:      60,
		{App: xmind, Category: activity.Other}:      60,
		{App: fox, Category: activity.Other}:        60,
		{App: "old chat", Category: activity.Other}: 60,
	}
	base := func() settings.Settings {
		set := settings.Default()
		set.Apps = suggestRows()
		return set
	}
	builtin := func(set settings.Settings) []settings.Category {
		return []settings.Category{{ID: "Work", Name: "工作", Colour: "lake"}, {ID: "Study", Name: "学习", Colour: "amber"},
			{ID: "Communication", Name: "沟通", Colour: "violet"}, {ID: "Entertainment", Name: "娱乐", Colour: "coral"}, {ID: "Other", Name: "其他", Colour: "grey"}}
	}
	check := func(name string, set settings.Settings, doc appnames.Doc, sug suggestfile.Doc, want map[string]offer) {
		t.Helper()
		if got := offers(set, doc, sug, totals); !maps.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	without := func(keys ...string) map[string]offer {
		m := maps.Clone(three)
		for _, k := range keys {
			delete(m, k)
		}
		return m
	}
	check("as recorded", base(), appnames.New(), suggestfile.New(), three)

	// Without the records, what they would have said is not known.
	withXMind := maps.Clone(three)
	withXMind[xmind] = offer{"Study", true}
	if got := offers(base(), appnames.New(), suggestfile.New(), nil); !maps.Equal(got, withXMind) {
		t.Error("no records", got)
	}

	kept, _ := suggestfile.New().Keep(wemeet)
	kept, _ = kept.Decline(player) // turned down is still an offer
	check("put into none by hand", base(), appnames.New(), kept, without(wemeet))

	set := base()
	set.Categories = builtin(set)
	set.Categories[3].Name = "摸鱼" // 娱乐 means something else now
	set.Categories[1].Colour = "lake"
	check("renamed", set, appnames.New(), suggestfile.New(), without(player))
	set.Categories = slices.Delete(builtin(set), 2, 3)
	set.Categories = append(set.Categories, settings.Category{ID: "k0000000a", Name: "沟通", Colour: "lake"})
	check("removed, another made of its name", set, appnames.New(), suggestfile.New(), without(wemeet))

	// Only what is recorded: in selected mode, what was chosen.
	set = base()
	set.Mode = settings.Selected
	set.Apps[0].Source = "user"
	check("selected", set, appnames.New(), suggestfile.New(), without(wemeet, player))

	// A part of another app has no category of its own, and a part that was in
	// a category speaks for the app.
	merged, err := appnames.New().Join(wemeet, []string{player}, "")
	if err != nil {
		t.Fatal(err)
	}
	check("part of another", base(), merged, suggestfile.New(), without(player))
	merged, _ = appnames.New().Join(sumatra, []string{xmind}, "")
	check("a part was in one", base(), merged, suggestfile.New(), without(sumatra))

	// Without a row, records written "other" read as 其他 and are left there.
	// With 其他 gone they read 未分类.
	set = base()
	set.Categories = builtin(set)[:4]
	withFox := maps.Clone(three)
	withFox[fox] = offer{"Communication", false}
	check("history only", set, appnames.New(), suggestfile.New(), withFox)
	check("named in names.json", set, appnames.New().Categorize([]string{fox}, settings.Uncategorized), suggestfile.New(), three)
	excluded := program("foxmail.exe", "Foxmail", settings.Uncategorized)
	excluded.ID, excluded.Policy = appid.Classic("foxmail.exe", "Tencent", "Foxmail").ID, "Exclude"
	set.Apps = append(set.Apps, excluded)
	check("left out under another identity", set, appnames.New(), suggestfile.New(), three)
}

// suggestHistory is a paused supervisor over a few hours of use of these.
func suggestHistory(t *testing.T) *history {
	t.Helper()
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	st := &settings.Store{Path: filepath.Join(r.dir, "settings.json")}
	loaded, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg := loaded.Settings
	cfg.Apps = suggestRows()
	if _, err := st.Save(cfg); err != nil {
		t.Fatal(err)
	}
	rules := activity.Rules{Apps: map[string]activity.Rule{}}
	at := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)
	var events []activity.Event
	record := func(key string, word activity.Category, n time.Duration) {
		rules.Apps[key] = activity.Rule{Category: word}
		events = append(events, using(key, "", at, n))
		at = at.Add(n + time.Minute)
	}
	record(keyOf("wemeetapp.exe"), activity.Other, 30*time.Minute)
	record(keyOf("sumatrapdf.exe"), activity.Other, 20*time.Minute)
	record(keyOf("potplayermini64.exe"), activity.Other, 10*time.Minute)
	record(keyOf("xmind.exe"), activity.Study, 5*time.Minute)
	record(keyOf("foxmail.exe"), activity.Other, 40*time.Minute)
	r.fill(rules, events...)
	h := &history{r: r, loc: time.UTC, first: "2026-09-01", last: "2026-09-01"}
	h.start(t)
	t.Cleanup(func() { h.stop(t) })
	return h
}

func (h *history) start(t *testing.T) {
	t.Helper()
	h.s = h.r.run(h.r.unhurried())
	h.r.waitPhase(Paused)
}

// stop ends the run and waits for it: nothing writes to the folder after.
func (h *history) stop(t *testing.T) {
	t.Helper()
	if h.s == nil {
		return
	}
	h.s.Stop()
	if _, ok := h.r.waitResult(5 * time.Second); !ok {
		t.Error("shutdown timeout")
	}
	h.s = nil
}

func (h *history) offered(t *testing.T) SuggestionsView {
	t.Helper()
	v, e := h.s.SuggestionsRead(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	return v
}

func (h *history) change(t *testing.T, p NamesPatch) NamesResult {
	t.Helper()
	v := h.offered(t)
	got, e := h.s.local().NamesUpdate(v.Rev, v.NamesRev, p)
	if e != nil {
		t.Fatal(e)
	}
	return got
}

func (h *history) patch(t *testing.T, p Patch) {
	t.Helper()
	v, e := h.s.SettingsGet()
	if e != nil {
		t.Fatal(e)
	}
	if _, e := h.s.local().SettingsUpdate(v.Rev, p); e != nil {
		t.Fatal(e)
	}
}

func (h *history) categoriesOfRows(t *testing.T) map[string]string {
	t.Helper()
	v, e := h.s.SettingsGet()
	if e != nil {
		t.Fatal(e)
	}
	out := map[string]string{}
	for _, a := range v.Settings.Apps {
		out[a.Name] = a.Category
	}
	return out
}

func offeredAs(list []Suggestion) []string {
	var out []string
	for _, a := range list {
		out = append(out, a.Name+" "+a.Category)
	}
	return out
}

func TestSuggestionsAreTakenTurnedDownAndUndone(t *testing.T) {
	h := suggestHistory(t)
	sumatra, wemeet, player := keyOf("sumatrapdf.exe"), keyOf("wemeetapp.exe"), keyOf("potplayermini64.exe")
	all := []string{"腾讯会议 Communication", "SumatraPDF Study", "PotPlayer Entertainment"} // the most used first
	v := h.offered(t)
	if !slices.Equal(offeredAs(v.Apps), all) || len(v.Declined) != 0 || v.State != "" {
		t.Fatalf("%q %q", offeredAs(v.Apps), offeredAs(v.Declined))
	}
	if v.Apps[0] != (Suggestion{Key: wemeet, Name: "腾讯会议", Category: "Communication", Seconds: 1800, Row: true}) {
		t.Fatalf("%+v", v.Apps[0])
	}
	before, rows := h.file(t, "settings.json"), h.categoriesOfRows(t)

	// Turned down: not offered again, listed apart; undone, as before.
	got := h.change(t, NamesPatch{Decline: &SuggestKeys{[]string{player}}})
	v = h.offered(t)
	if !slices.Equal(offeredAs(v.Apps), all[:2]) || !slices.Equal(offeredAs(v.Declined), all[2:]) || v.NamesRev != got.NamesRev || got.Undo != got.NamesRev {
		t.Fatalf("%q %q %+v", offeredAs(v.Apps), offeredAs(v.Declined), got)
	}
	if !bytes.Equal(h.file(t, "settings.json"), before) {
		t.Fatal("turning down moved the settings")
	}
	h.change(t, NamesPatch{Undo: &got.Undo})
	if _, err := os.Stat(filepath.Join(h.r.dir, suggestfile.FileName)); !os.IsNotExist(err) || len(h.offered(t).Apps) != 3 {
		t.Fatal("not undone", err)
	}
	h.change(t, NamesPatch{Decline: &SuggestKeys{[]string{player}}})

	// Taken, both at once, under the revisions that were read.
	v = h.offered(t)
	if _, e := h.s.local().NamesUpdate(v.Rev-1, v.NamesRev, NamesPatch{Suggest: &SuggestKeys{[]string{sumatra}}}); e == nil || e.Code != ipc.CodeConflict {
		t.Fatal("stale revision", e)
	}
	for _, wrong := range [][]string{{}, {keyOf("blender.exe")}, {keyOf("acad.exe")}, {keyOf("xmind.exe")}, {"nobody"}, {sumatra, sumatra}, {sumatra, "nobody"}} {
		if _, e := h.s.local().NamesUpdate(v.Rev, v.NamesRev, NamesPatch{Suggest: &SuggestKeys{wrong}}); e == nil || e.Code != ipc.CodeInvalid {
			t.Fatal("accepted", wrong, e)
		}
	}
	if !maps.Equal(h.categoriesOfRows(t), rows) {
		t.Fatal("a refused change moved a row")
	}
	got = h.change(t, NamesPatch{Suggest: &SuggestKeys{[]string{sumatra, wemeet}}})
	now := h.categoriesOfRows(t)
	if now["SumatraPDF"] != "Study" || now["腾讯会议"] != "Communication" || now["PotPlayer"] != settings.Uncategorized || now["Blender"] != "Work" {
		t.Fatal(now)
	}
	if v = h.offered(t); len(v.Apps) != 0 || !slices.Equal(offeredAs(v.Declined), all[2:]) || got.Undo == 0 {
		t.Fatal(offeredAs(v.Apps))
	}
	h.change(t, NamesPatch{Undo: &got.Undo})
	if !maps.Equal(h.categoriesOfRows(t), rows) || !slices.Equal(offeredAs(h.offered(t).Apps), all[:2]) {
		t.Fatal("not as it was", h.categoriesOfRows(t))
	}

	// One that was turned down can still be taken.
	h.change(t, NamesPatch{Suggest: &SuggestKeys{[]string{player}}})
	if h.categoriesOfRows(t)["PotPlayer"] != "Entertainment" {
		t.Fatal("not taken")
	}

	// Put into no category by hand, by either way: not offered again, also
	// after a restart.
	h.change(t, NamesPatch{Suggest: &SuggestKeys{[]string{sumatra}}})
	h.patch(t, Patch{Categories: &CategoryChange{Keys: []string{appid.Classic("sumatrapdf.exe", "", "").ID}, Category: settings.Uncategorized}})
	h.change(t, NamesPatch{Categorize: &CategorizeNames{Keys: []string{wemeet}, Category: settings.Uncategorized}})
	if v = h.offered(t); len(v.Apps) != 0 {
		t.Fatal("offered against a choice", offeredAs(v.Apps))
	}
	h.stop(t)
	h.start(t)
	if v = h.offered(t); len(v.Apps) != 0 || v.State != "" {
		t.Fatal("forgotten", offeredAs(v.Apps))
	}
}

// Those taken and those turned down with them are one change: refused whole,
// and undone whole.
func TestSuggestionsTakenAndTurnedDownTogether(t *testing.T) {
	h := suggestHistory(t)
	sumatra, wemeet, player := keyOf("sumatrapdf.exe"), keyOf("wemeetapp.exe"), keyOf("potplayermini64.exe")
	rows, v := h.categoriesOfRows(t), h.offered(t)
	both := func(take, down []string) NamesPatch {
		return NamesPatch{Suggest: &SuggestKeys{take}, Decline: &SuggestKeys{down}}
	}
	for what, p := range map[string]NamesPatch{
		"one in both":      both([]string{sumatra}, []string{sumatra}),
		"one not offered":  both([]string{sumatra}, []string{keyOf("blender.exe")}),
		"none turned down": both([]string{sumatra}, nil),
		"one twice":        both([]string{sumatra}, []string{player, player}),
	} {
		if _, e := h.s.local().NamesUpdate(v.Rev, v.NamesRev, p); e == nil || e.Code != ipc.CodeInvalid {
			t.Fatal(what, e)
		}
	}
	id := uint64(1)
	for what, p := range map[string]NamesPatch{
		"beside an undo": {Undo: &id, Decline: &SuggestKeys{[]string{player}}},
		"all three":      {Undo: &id, Suggest: &SuggestKeys{[]string{sumatra}}, Decline: &SuggestKeys{[]string{player}}},
	} {
		if _, e := h.s.local().NamesUpdate(v.Rev, v.NamesRev, p); e == nil || e.Code != ipc.CodeBadRequest {
			t.Fatal(what, e)
		}
	}
	if !maps.Equal(h.categoriesOfRows(t), rows) || h.file(t, suggestfile.FileName) != nil {
		t.Fatal("a refused change was made in part")
	}

	got := h.change(t, both([]string{sumatra, wemeet}, []string{player}))
	now := h.categoriesOfRows(t)
	if now["SumatraPDF"] != "Study" || now["腾讯会议"] != "Communication" || now["PotPlayer"] != settings.Uncategorized {
		t.Fatal(now)
	}
	if v = h.offered(t); len(v.Apps) != 0 || !slices.Equal(offeredAs(v.Declined), []string{"PotPlayer Entertainment"}) || got.Undo != v.NamesRev {
		t.Fatal(offeredAs(v.Apps), offeredAs(v.Declined), got)
	}
	// One turned down already cannot be turned down with others again.
	h.change(t, NamesPatch{Undo: &got.Undo})
	if !maps.Equal(h.categoriesOfRows(t), rows) || h.file(t, suggestfile.FileName) != nil || len(h.offered(t).Apps) != 3 {
		t.Fatal("not as it was", h.categoriesOfRows(t), offeredAs(h.offered(t).Apps))
	}
	h.change(t, NamesPatch{Decline: &SuggestKeys{[]string{player}}})
	v = h.offered(t)
	if _, e := h.s.local().NamesUpdate(v.Rev, v.NamesRev, both([]string{sumatra}, []string{player})); e == nil || e.Code != ipc.CodeInvalid {
		t.Fatal("turned down twice", e)
	}

	// Kept: another run shows the same.
	h.change(t, both([]string{sumatra}, []string{wemeet}))
	h.stop(t)
	h.start(t)
	if v = h.offered(t); len(v.Apps) != 0 || len(v.Declined) != 2 || h.categoriesOfRows(t)["SumatraPDF"] != "Study" {
		t.Fatal(offeredAs(v.Apps), offeredAs(v.Declined))
	}
}

// An app that is only in the history is given its category in names.json, and
// undone there.
func TestSuggestionForAnAppWithoutARow(t *testing.T) {
	h := suggestHistory(t)
	fox := keyOf("foxmail.exe")
	if v := h.offered(t); slices.ContainsFunc(v.Apps, func(a Suggestion) bool { return a.Key == fox }) {
		t.Fatal("读作其他, and offered")
	}
	h.patch(t, Patch{Category: &CategoryEdit{Action: "remove", ID: "Other"}})
	v := h.offered(t)
	i := slices.IndexFunc(v.Apps, func(a Suggestion) bool { return a.Key == fox })
	if i != 0 || v.Apps[i].Row || v.Apps[i].Category != "Communication" || v.Apps[i].Seconds != 2400 {
		t.Fatalf("%+v", v.Apps)
	}
	got := h.change(t, NamesPatch{Suggest: &SuggestKeys{[]string{fox, keyOf("wemeetapp.exe")}}})
	doc, _ := (&appnames.Store{Path: filepath.Join(h.r.dir, appnames.FileName)}).Load()
	if doc.Names[fox] != "Communication" || h.categoriesOfRows(t)["腾讯会议"] != "Communication" {
		t.Fatal(doc.Names)
	}
	h.change(t, NamesPatch{Undo: &got.Undo})
	if _, err := os.Stat(filepath.Join(h.r.dir, appnames.FileName)); !os.IsNotExist(err) || h.categoriesOfRows(t)["腾讯会议"] != settings.Uncategorized {
		t.Fatal("not as it was", err)
	}
	// Taken into names.json alone, with another turned down beside it.
	got = h.change(t, NamesPatch{Suggest: &SuggestKeys{[]string{fox}}, Decline: &SuggestKeys{[]string{keyOf("wemeetapp.exe")}}})
	doc, _ = (&appnames.Store{Path: filepath.Join(h.r.dir, appnames.FileName)}).Load()
	if v = h.offered(t); doc.Names[fox] != "Communication" || len(v.Declined) != 1 {
		t.Fatal(doc.Names, offeredAs(v.Declined))
	}
	h.change(t, NamesPatch{Undo: &got.Undo})
	if v = h.offered(t); h.file(t, appnames.FileName) != nil || h.file(t, suggestfile.FileName) != nil || len(v.Declined) != 0 {
		t.Fatal("not as it was", offeredAs(v.Declined))
	}
}

// What was turned down cannot be known from a file that cannot be read: no
// offer is made, and the file stays.
func TestSuggestionsWithAFileOfALaterVersion(t *testing.T) {
	h := suggestHistory(t)
	h.stop(t)
	path := filepath.Join(h.r.dir, suggestfile.FileName)
	later := []byte(`{"version":2}`)
	if err := os.WriteFile(path, later, 0o600); err != nil {
		t.Fatal(err)
	}
	h.start(t)
	v := h.offered(t)
	if v.State != suggestfile.StateNewer || len(v.Apps) != 0 {
		t.Fatal(v.State, offeredAs(v.Apps))
	}
	for _, p := range []NamesPatch{{Suggest: &SuggestKeys{[]string{keyOf("sumatrapdf.exe")}}}, {Decline: &SuggestKeys{[]string{keyOf("sumatrapdf.exe")}}}} {
		if _, e := h.s.local().NamesUpdate(v.Rev, v.NamesRev, p); e == nil || e.Code != ipc.CodeInvalid {
			t.Fatal(e)
		}
	}
	// A category can still be changed by hand.
	h.patch(t, Patch{Categories: &CategoryChange{Keys: []string{appid.Classic("blender.exe", "", "").ID}, Category: settings.Uncategorized}})
	if b, _ := os.ReadFile(path); !bytes.Equal(b, later) {
		t.Fatal("overwritten")
	}
}
