package supervisor

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/csvexport"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/zone"
)

// The names of the generated histories: rows of both kinds, and names that
// have none, several of them the same software.
var historyRows = []settings.App{
	{Exe: "editor.exe", Name: "Editor", Category: "Work", Policy: "Standard", Source: "user"},
	{Exe: "chat.exe", Name: "Chat", Category: "Communication", Policy: "Standard", Source: "user"},
	{ID: appid.Classic("reader.exe", "P", "Reader").ID, Exe: "reader.exe", Name: "Reader", Category: "Study", Policy: "Standard", Source: "catalog"},
	{ID: appid.Classic("player.exe", "P", "Player").ID, Exe: "player.exe", Name: "Player", Category: "Entertainment", Policy: "Standard", Source: "catalog"},
}

var historyOld = []string{"editor old", "Editor x64", "旧编辑器", "微信", "WeChat", "vscode", "VS Code", "old chat", "播放器"}

type history struct {
	r           *rig
	s           *Supervisor
	loc         *time.Location
	first, last string
	rows        []settings.App
	keys        []string // stored names
}

// newHistory records about five weeks of use around midnights and a change of
// clocks, with short and long idle runs, and opens it paused.
func newHistory(t *testing.T, seed uint64, zoneName string) *history {
	t.Helper()
	loc, err := time.LoadLocation(zoneName)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(seed, 7))
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	st := &settings.Store{Path: filepath.Join(r.dir, "settings.json")}
	loaded, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg := loaded.Settings
	cfg.Apps = slices.Clone(historyRows)
	if _, err := st.Save(cfg); err != nil {
		t.Fatal(err)
	}
	h := &history{r: r, loc: loc, rows: historyRows}
	rules := activity.Rules{Apps: map[string]activity.Rule{}}
	words := []activity.Category{activity.Work, activity.Study, activity.Other}
	for _, a := range historyRows {
		h.keys = append(h.keys, a.StorageKey())
		rules.Apps[a.StorageKey()] = activity.Rule{Category: categoryOf(a.Category)}
	}
	for _, name := range historyOld {
		h.keys = append(h.keys, name)
		rules.Apps[name] = activity.Rule{Category: words[rng.IntN(len(words))]}
	}
	var events []activity.Event
	at := time.Date(2026, 9, 25, 20, 0, 0, 0, loc)
	end := time.Date(2026, 11, 8, 4, 0, 0, 0, loc)
	for at.Before(end) {
		n := time.Duration(30+rng.IntN(5000)) * time.Second
		state := activity.Active
		switch rng.IntN(8) {
		case 0:
			state, n = activity.Idle, time.Duration(20+rng.IntN(600))*time.Second
		case 1:
			state = activity.ForegroundVideo
		}
		e := using(h.keys[rng.IntN(len(h.keys))], "", at, n)
		e.State = state
		events = append(events, e)
		at = at.Add(n)
		if rng.IntN(3) == 0 {
			at = at.Add(time.Duration(rng.IntN(20000)) * time.Second)
		}
	}
	r.fill(rules, events...)
	h.first = events[0].Start.In(loc).Format(time.DateOnly)
	h.last = events[len(events)-1].End.In(loc).Format(time.DateOnly)
	d := r.unhurried()
	d.Zone = zone.Fixed(loc)
	h.s = r.run(d)
	r.waitPhase(Paused)
	t.Cleanup(func() {
		h.s.Stop()
		if _, ok := r.waitResult(5 * time.Second); !ok {
			t.Error("shutdown timeout")
		}
	})
	return h
}

type spot struct {
	date, name string
	hour       int64
}

type views struct {
	seconds    map[spot]int64             // from days.read
	day        map[string]int64           // each day's total
	categories map[string]map[string]bool // by shown name, as sent
	csv        map[[2]string]int64        // date, name
	csvCat     map[string]map[string]bool
	raw        string // every answer, for equality
}

// look reads every view of the whole history and checks that each adds up.
func (h *history) look(t *testing.T) views {
	t.Helper()
	v := views{seconds: map[spot]int64{}, day: map[string]int64{}, categories: map[string]map[string]bool{},
		csv: map[[2]string]int64{}, csvCat: map[string]map[string]bool{}}
	var raw strings.Builder
	got, e := h.s.ReadDays(t.Context(), h.first, h.last, 1)
	if e != nil || got.From != h.first {
		t.Fatal(got.From, e)
	}
	for _, d := range got.Days {
		for u := range slices.Chunk(d.Uses, 4) {
			name := got.Targets[u[0]].Name
			v.seconds[spot{d.Date, name, u[2]}] += u[3]
			v.day[d.Date] += u[3]
			if v.categories[name] == nil {
				v.categories[name] = map[string]bool{}
			}
			v.categories[name][string(got.Categories[u[1]])] = true
		}
		var run int64
		for r := range slices.Chunk(d.Runs, 3) {
			run += r[2]
		}
		if run != v.day[d.Date] {
			t.Fatal("runs and uses differ on", d.Date, run, v.day[d.Date])
		}
		fmt.Fprint(&raw, d, "\n")
	}
	for i, target := range got.Targets {
		if slices.Index(got.Targets, target) != i {
			t.Fatal("an app twice in the answer", target)
		}
	}
	day, _ := time.Parse(time.DateOnly, h.first)
	for ; day.Format(time.DateOnly) <= h.last; day = day.AddDate(0, 0, 1) {
		date := day.Format(time.DateOnly)
		res, e := h.s.ReadDay(t.Context(), date, 1)
		if e != nil {
			t.Fatal(date, e)
		}
		d := res.Day
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		raw.Write(b)
		report := d.Snapshot.Unified
		byName, byCategory := map[string]int64{}, map[activity.Category]int64{}
		var total int64
		var before time.Time
		for i, p := range report.Timeline {
			n := p.End.Unix() - p.Start.Unix()
			if p.Start.Before(before) || n <= 0 || d.Targets[d.Keys.Unified[i]].Name != p.App || d.Targets[d.Keys.Apps[i]].Name != p.App {
				t.Fatal("timeline broken on", date, i)
			}
			before = p.End
			byName[p.App] += n
			byCategory[p.Category] += n
			total += n
		}
		if total != report.TotalSeconds || total != v.day[date] || !reflect.DeepEqual(byCategory, report.CategorySeconds) && total > 0 {
			t.Fatal("totals differ on", date, total, report.TotalSeconds, v.day[date], byCategory, report.CategorySeconds)
		}
		var hourly int64
		for _, n := range report.HourlySeconds {
			hourly += n
		}
		ranked := func(rows []activity.Usage) map[string]int64 {
			m := map[string]int64{}
			for _, u := range rows {
				if _, twice := m[u.Name]; twice {
					t.Fatal("ranked twice", u.Name)
				}
				m[u.Name] = u.Seconds
			}
			return m
		}
		if hourly != total || total > 0 && (!reflect.DeepEqual(ranked(report.Ranking), byName) || !reflect.DeepEqual(ranked(d.Snapshot.AppsRanking), byName)) || len(d.Targets) != len(byName) {
			t.Fatal("ranking differs on", date)
		}
		for name, n := range byName {
			var sums int64
			for hour := range int64(24) {
				sums += v.seconds[spot{date, name, hour}]
			}
			if sums != n {
				t.Fatal("days.read and day.read differ", date, name, sums, n)
			}
		}
		read, set, err := h.s.Day(t.Context(), date)
		if err != nil {
			t.Fatal(err)
		}
		out := csvexport.FromView(read, csvexport.Categories(set, lang.ZH), lang.ZH)
		for _, x := range out.Totals {
			v.csv[[2]string{date, x.App}] += x.Seconds
		}
		for _, x := range out.Intervals {
			if v.csvCat[x.App] == nil {
				v.csvCat[x.App] = map[string]bool{}
			}
			v.csvCat[x.App][x.Category] = true
		}
		for name, n := range byName {
			if v.csv[[2]string{date, name}] != n {
				t.Fatal("csv differs", date, name)
			}
		}
		fmt.Fprint(&raw, out)
	}
	v.raw = raw.String()
	return v
}

func (h *history) names(t *testing.T) NamesView {
	t.Helper()
	v, e := h.s.NamesRead(t.Context(), true)
	if e != nil || !v.Counted {
		t.Fatal(v, e)
	}
	return v
}

func (h *history) update(t *testing.T, p NamesPatch) NamesResult {
	t.Helper()
	v := h.names(t)
	got, e := h.s.local().NamesUpdate(v.Rev, v.NamesRev, p)
	if e != nil {
		b, _ := json.Marshal(p)
		t.Fatal(string(b), e)
	}
	return got
}

func (h *history) row(key string) bool {
	return slices.ContainsFunc(h.rows, func(a settings.App) bool { return a.StorageKey() == key })
}

func (h *history) file(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(h.r.dir, name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return b
}

// For random merges and categories, every view and the CSV count the same
// seconds as without them, and a merged app has what its names had together.
func TestMergedTotalsAgreeEverywhere(t *testing.T) {
	for seed, zoneName := range map[uint64]string{1: "America/Havana", 2: "Australia/Lord_Howe", 3: "Asia/Shanghai"} {
		t.Run(zoneName, func(t *testing.T) {
			rng := rand.New(rand.NewPCG(seed, 11))
			h := newHistory(t, seed, zoneName)
			database := sha256.Sum256(h.file(t, "ohmytai.db"))
			base := h.look(t)
			alone := h.names(t)
			shownAlone := map[string]string{} // key to name, unmerged
			for _, a := range alone.Apps {
				shownAlone[a.Key] = a.Name
				var seconds int64
				for k, n := range base.seconds {
					if k.name == a.Name {
						seconds += n
					}
				}
				if seconds != a.Seconds {
					t.Fatal("the list counts", a.Name, a.Seconds, "the views", seconds)
				}
			}
			if len(alone.Apps) != len(h.keys) {
				t.Fatal("names missing", len(alone.Apps), len(h.keys))
			}
			chosen := map[string]string{} // head or lone key to the category put on it
			for step := range 14 {
				apps := h.names(t).Apps
				rng.Shuffle(len(apps), func(i, j int) { apps[i], apps[j] = apps[j], apps[i] })
				switch op := rng.IntN(5); {
				case op <= 2 && len(apps) > 3: // merge
					some := apps[:2+rng.IntN(2)]
					head := some[0]
					if i := slices.IndexFunc(some, func(a AppName) bool { return a.Row }); i >= 0 {
						head = some[i]
					}
					var parts []string
					for _, a := range some {
						if a.Key != head.Key {
							parts = append(parts, a.Key)
							delete(chosen, a.Key)
						}
					}
					h.update(t, NamesPatch{Merge: &MergeNames{Head: head.Key, Names: parts}})
				case op == 3: // categories, on rows and names alike
					category := []string{"Work", "Study", "Entertainment", settings.Uncategorized}[rng.IntN(4)]
					var keys []string
					for _, a := range apps[:1+rng.IntN(4)] {
						keys = append(keys, a.Key)
						chosen[a.Key] = category
					}
					h.update(t, NamesPatch{Categorize: &CategorizeNames{Keys: keys, Category: category}})
				default: // split
					if i := slices.IndexFunc(apps, func(a AppName) bool { return len(a.Parts) > 0 }); i >= 0 {
						delete(chosen, apps[i].Key)
						h.update(t, NamesPatch{Split: &SplitNames{Head: apps[i].Key}})
					}
				}
				if step%7 != 6 {
					continue
				}
				now, list := h.look(t), h.names(t)
				if !reflect.DeepEqual(now.day, base.day) {
					t.Fatal("a day's total changed", now.day, base.day)
				}
				want := map[spot]int64{}
				head := map[string]string{} // unmerged name to merged name
				var apartNames int
				for _, a := range list.Apps {
					head[shownAlone[a.Key]] = a.Name
					apartNames++
					for _, p := range a.Parts {
						head[shownAlone[p.Key]] = a.Name
						apartNames++
					}
				}
				if apartNames != len(h.keys) {
					t.Fatal("names lost or doubled", apartNames, list.Apps)
				}
				for k, n := range base.seconds {
					want[spot{k.date, head[k.name], k.hour}] += n
				}
				if !reflect.DeepEqual(now.seconds, want) {
					t.Fatal("merged seconds differ from the sum of their names")
				}
				for _, a := range list.Apps {
					var seconds int64
					for k, n := range now.seconds {
						if k.name == a.Name {
							seconds += n
						}
					}
					if seconds != a.Seconds {
						t.Fatal("list and views differ", a.Name, a.Seconds, seconds)
					}
					// One category: a name's own when it is merged or was set.
					if !a.Row && (len(a.Parts) > 0 || a.Category != "") && a.Seconds > 0 {
						if len(now.categories[a.Name]) != 1 || len(now.csvCat[a.Name]) != 1 {
							t.Fatal("more than one category", a.Name, now.categories[a.Name], now.csvCat[a.Name])
						}
					}
					if c, ok := chosen[a.Key]; ok && !a.Row && !now.categories[a.Name][strings.ToLower(c)] && a.Seconds > 0 {
						t.Fatal("not in the chosen category", a.Name, c, now.categories[a.Name])
					}
				}
			}
			if sha256.Sum256(h.file(t, "ohmytai.db")) != database {
				t.Fatal("the database changed")
			}
		})
	}
}

// Undo right after, and 拆开 at any later time, give back the file byte for
// byte and every view.
func TestUndoAndSplitRestoreEverything(t *testing.T) {
	h := newHistory(t, 4, "Europe/Berlin")
	chat := h.rows[1].StorageKey()
	type state struct {
		file, categories []byte
		views            string
	}
	take := func() state {
		return state{h.file(t, appnames.FileName), h.file(t, "categories.json"), h.look(t).raw}
	}
	same := func(label string, want state) {
		t.Helper()
		got := take()
		if !bytes.Equal(got.file, want.file) || !bytes.Equal(got.categories, want.categories) || got.views != want.views {
			t.Fatalf("%s did not restore: file %q want %q, views equal %v", label, got.file, want.file, got.views == want.views)
		}
	}
	rowCategories := func() (out []string) {
		v, _ := h.s.SettingsGet()
		for _, a := range v.Settings.Apps {
			out = append(out, a.Name+"="+a.Category)
		}
		return out
	}
	none := take()
	if none.file != nil {
		t.Fatal("a file before anything was done")
	}

	// Each change on the state before it, undone at once.
	for _, p := range []NamesPatch{
		{Merge: &MergeNames{Head: "微信", Names: []string{"WeChat"}}},
		{Categorize: &CategorizeNames{Keys: []string{"vscode", "VS Code"}, Category: "Study"}},
		{Merge: &MergeNames{Head: h.rows[0].StorageKey(), Names: []string{"editor old", "Editor x64", "旧编辑器"}}},
		{Categorize: &CategorizeNames{Keys: []string{"old chat", chat}, Category: "Entertainment"}},
		{Merge: &MergeNames{Head: chat, Names: []string{"微信", "old chat"}}},
		{Split: &SplitNames{Head: chat}},
	} {
		before, rows := take(), rowCategories()
		done := h.update(t, p)
		if done.Undo == 0 {
			t.Fatal("nothing to undo")
		}
		h.update(t, NamesPatch{Undo: &done.Undo})
		same("undo", before)
		if !slices.Equal(rowCategories(), rows) {
			t.Fatal("undo left a row moved", rowCategories(), rows)
		}
		// An undo cannot be undone, and an old one is refused.
		v := h.names(t)
		if _, e := h.s.local().NamesUpdate(v.Rev, v.NamesRev, NamesPatch{Undo: &done.Undo}); e == nil || e.Code != ipc.CodeInvalid {
			t.Fatal("undone twice", e)
		}
		h.update(t, p)
	}

	// 拆开 later, with other changes between.
	h.update(t, NamesPatch{Categorize: &CategorizeNames{Keys: []string{"old chat"}, Category: "Work"}})
	before := take()
	h.update(t, NamesPatch{Merge: &MergeNames{Head: "vscode", Names: []string{"VS Code", "old chat"}}})
	h.update(t, NamesPatch{Categorize: &CategorizeNames{Keys: []string{"vscode"}, Category: "Communication"}})
	h.update(t, NamesPatch{Split: &SplitNames{Head: "vscode"}})
	same("拆开", before)

	// A merge of merged apps gives them back as they were, category and all,
	// also when a part of one becomes the head.
	h.update(t, NamesPatch{Merge: &MergeNames{Head: "vscode", Names: []string{"VS Code"}}})
	h.update(t, NamesPatch{Categorize: &CategorizeNames{Keys: []string{"vscode"}, Category: "Communication"}})
	before = take()
	for _, c := range []struct {
		label, head string
		names       []string
	}{
		{"into an app with a row", chat, []string{"vscode"}},
		{"into another name", "old chat", []string{"vscode"}},
		{"a part leads", "VS Code", []string{"vscode"}},
		{"a part leads others", "VS Code", []string{"vscode", "old chat"}},
	} {
		h.update(t, NamesPatch{Merge: &MergeNames{Head: c.head, Names: c.names}})
		if c.head != chat {
			h.update(t, NamesPatch{Categorize: &CategorizeNames{Keys: []string{c.head}, Category: "Entertainment"}})
		}
		h.update(t, NamesPatch{Split: &SplitNames{Head: c.head}})
		same("拆开, "+c.label, before)
		// And with another name added to the same app in between.
		h.update(t, NamesPatch{Merge: &MergeNames{Head: c.head, Names: c.names}})
		h.update(t, NamesPatch{Merge: &MergeNames{Head: c.head, Names: []string{"播放器"}}})
		h.update(t, NamesPatch{Split: &SplitNames{Head: c.head}})
		same("拆开 after names were added one by one, "+c.label, before)
		if got := h.names(t); !slices.ContainsFunc(got.Apps, func(a AppName) bool {
			return a.Key == "vscode" && len(a.Parts) == 1 && a.Parts[0].Key == "VS Code" && a.Category == "Communication"
		}) {
			t.Fatal("the earlier app is not back", c.label, got.Apps)
		}
	}

	h.update(t, NamesPatch{Split: &SplitNames{Head: "vscode"}})

	// A stale page is told so.
	v := h.names(t)
	if _, e := h.s.local().NamesUpdate(v.Rev, v.NamesRev-1, NamesPatch{Split: &SplitNames{Head: "vscode"}}); e == nil || e.Code != ipc.CodeConflict {
		t.Fatal(e)
	}
	// What is no rule of this file is refused and changes nothing.
	for name, p := range map[string]NamesPatch{
		"a part as head":        {Merge: &MergeNames{Head: "editor old", Names: []string{"vscode"}}},
		"a row under a name":    {Merge: &MergeNames{Head: "vscode", Names: []string{chat}}},
		"itself":                {Merge: &MergeNames{Head: "vscode", Names: []string{"vscode"}}},
		"unknown category":      {Categorize: &CategorizeNames{Keys: []string{"vscode"}, Category: "k00000000"}},
		"split what is one":     {Split: &SplitNames{Head: "vscode"}},
		"a name that is a path": {Categorize: &CategorizeNames{Keys: []string{`a\b`}, Category: "Work"}},
	} {
		kept := h.file(t, appnames.FileName)
		v := h.names(t)
		if _, e := h.s.local().NamesUpdate(v.Rev, v.NamesRev, p); e == nil {
			t.Fatal("accepted", name)
		}
		if !bytes.Equal(h.file(t, appnames.FileName), kept) {
			t.Fatal("changed by", name)
		}
	}
}
