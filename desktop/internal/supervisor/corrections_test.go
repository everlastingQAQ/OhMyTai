package supervisor

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/correction"
	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/correctionfile"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/zone"
)

// seconds is every counted second of the history, by the name shown.
func (h *history) seconds(t *testing.T) map[int64]string {
	t.Helper()
	out := map[int64]string{}
	day, _ := time.Parse(time.DateOnly, h.first)
	for ; day.Format(time.DateOnly) <= h.last; day = day.AddDate(0, 0, 1) {
		res, e := h.s.ReadDay(t.Context(), day.Format(time.DateOnly), 1)
		if e != nil {
			t.Fatal(e)
		}
		for _, v := range res.Day.Snapshot.Unified.Timeline {
			for sec := v.Start.Unix(); sec < v.End.Unix(); sec++ {
				out[sec] = v.App
			}
		}
	}
	return out
}

func (h *history) correct(t *testing.T, p CorrectionsPatch) CorrectionsResult {
	t.Helper()
	v, e := h.s.CorrectionsRead()
	if e != nil {
		t.Fatal(e)
	}
	got, e := h.s.local().CorrectionsUpdate(v.Rev, p)
	if e != nil {
		t.Fatal(e, p.Add)
	}
	return got
}

// For random corrections every view, the list of apps and the CSV count the
// same seconds: those of the record, with each corrected stretch taken out or
// given to its app, whatever the app has since been merged into.
func TestCorrectionsAgreeEverywhere(t *testing.T) {
	for seed, zoneName := range map[uint64]string{1: "America/Havana", 2: "Australia/Lord_Howe"} {
		t.Run(zoneName, func(t *testing.T) {
			rng := rand.New(rand.NewPCG(seed, 436))
			h := newHistory(t, seed, zoneName)
			database := sha256.Sum256(h.file(t, "ohmytai.db"))
			base, record := h.look(t), h.seconds(t)
			key := map[string]string{} // shown name to key, unmerged
			for _, a := range h.names(t).Apps {
				key[a.Name] = a.Key
			}
			recorded := slices.Sorted(maps.Keys(record))

			var made []correction.Correction
			var merged []string // heads
			check := func() {
				t.Helper()
				now, list := h.look(t), h.names(t)
				shown := map[string]string{} // key to the name shown now
				for _, a := range list.Apps {
					shown[a.Key] = a.Name
					for _, p := range a.Parts {
						shown[p.Key] = a.Name
					}
				}
				want := map[int64]string{}
				for sec, name := range record {
					want[sec] = key[name]
				}
				for _, c := range made {
					for sec := c.Start; sec < c.End; sec++ {
						_, counted := record[sec]
						switch {
						case !counted:
						case c.App == "":
							delete(want, sec)
						default:
							want[sec] = c.App
						}
					}
				}
				for sec, k := range want {
					// An app all of whose time is gone is no longer listed.
					if shown[k] != "" {
						want[sec] = shown[k]
					}
				}
				got := h.seconds(t)
				if len(got) > len(record) || !maps.Equal(got, want) {
					t.Fatal("seconds shown", len(got), "expected", len(want))
				}
				apps := map[string]int64{}
				for _, name := range got {
					apps[name]++
				}
				for _, a := range list.Apps {
					if a.Seconds != apps[a.Name] {
						t.Fatal("the list counts", a.Name, a.Seconds, "the views", apps[a.Name])
					}
					delete(apps, a.Name)
				}
				if len(apps) != 0 {
					t.Fatal("shown but not listed", apps)
				}
				var total int64
				for _, n := range now.day {
					total += n
				}
				if total != int64(len(got)) {
					t.Fatal("days.read has", total, "day.read", len(got))
				}
			}
			for step := range 18 {
				from := recorded[rng.IntN(len(recorded))]
				add := &AddCorrection{Start: from - rng.Int64N(120), End: from + 1 + rng.Int64N([]int64{600, 20000, correction.MaxSeconds - 200}[rng.IntN(3)])}
				if rng.IntN(3) > 0 {
					// Only an app the history still has can be chosen.
					apps := h.names(t).Apps
					add.App = apps[rng.IntN(len(apps))].Key
				}
				h.correct(t, CorrectionsPatch{Add: add})
				v, e := h.s.CorrectionsRead()
				if e != nil {
					t.Fatal(e)
				}
				c := v.Corrections[len(v.Corrections)-1]
				made = append(made, correction.Correction{ID: c.ID, Start: c.Start, End: c.End, App: c.App})
				if step%6 != 5 {
					continue
				}
				check()
				// A later merge takes corrected time along.
				apps := h.names(t).Apps
				rng.Shuffle(len(apps), func(i, j int) { apps[i], apps[j] = apps[j], apps[i] })
				i := slices.IndexFunc(apps, func(a AppName) bool { return !a.Row && len(a.Parts) == 0 })
				j := slices.IndexFunc(apps, func(a AppName) bool { return a.Row && len(a.Parts) == 0 })
				if i >= 0 && j >= 0 {
					h.update(t, NamesPatch{Merge: &MergeNames{Head: apps[j].Key, Names: []string{apps[i].Key}}})
					merged = append(merged, apps[j].Key)
					check()
				}
			}
			for _, head := range slices.Backward(merged) {
				h.update(t, NamesPatch{Split: &SplitNames{Head: head}})
			}
			check()
			if sha256.Sum256(h.file(t, "ohmytai.db")) != database {
				t.Fatal("the database changed")
			}
			for len(made) > 0 {
				i := rng.IntN(len(made))
				h.correct(t, CorrectionsPatch{Undo: &made[i].ID})
				made = slices.Delete(made, i, i+1)
			}
			if h.look(t).raw != base.raw {
				t.Fatal("undoing everything does not give back what was")
			}
			// The file says that there is nothing: its removal could be lost.
			if got := string(h.file(t, correctionfile.FileName)); got != `{"version":1,"corrections":[]}`+"\n" {
				t.Fatalf("the file after undoing everything: %q", got)
			}
		})
	}
}

// desk is a recording supervisor with a clock of its own.
type desk struct {
	r    *rig
	s    *Supervisor
	now  atomic.Int64 // Unix seconds
	fail atomic.Bool  // the write of corrections.json
}

var deskDay = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

const deskDate = "2026-12-02"

func openDesk(t *testing.T, dir string, lock *lockTable, paused bool) *desk {
	t.Helper()
	d := &desk{r: newRig(t, dir, lock)}
	d.now.Store(deskDay.Unix() + 3600)
	deps := d.r.unhurried()
	deps.Now = func() time.Time { return time.Unix(d.now.Load(), 0) }
	deps.CorrectionsWrite = func(path string, b []byte) error {
		if d.fail.Load() {
			return errors.New("synthetic write failure")
		}
		return settings.WriteAtomic(path, b)
	}
	d.s = d.r.run(deps)
	if paused {
		d.r.waitPhase(Paused)
	} else {
		d.r.waitPhase(Recording)
	}
	return d
}

func (d *desk) stop(t *testing.T) {
	t.Helper()
	d.s.Stop()
	if _, ok := d.r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}

func (d *desk) total(t *testing.T) int64 {
	t.Helper()
	res, e := d.s.ReadDay(t.Context(), deskDate, 1)
	if e != nil {
		t.Fatal(e)
	}
	return res.Day.Snapshot.Unified.TotalSeconds
}

func (d *desk) rev(t *testing.T) uint64 {
	t.Helper()
	v, e := d.s.CorrectionsRead()
	if e != nil {
		t.Fatal(e)
	}
	return v.Rev
}

func (d *desk) add(t *testing.T, from, to int64, app string) (CorrectionsResult, *ipc.Error) {
	t.Helper()
	return d.s.local().CorrectionsUpdate(d.rev(t), CorrectionsPatch{Add: &AddCorrection{Start: deskDay.Unix() + from, End: deskDay.Unix() + to, App: app}})
}

// wait lets the writes of what was pushed arrive.
func (d *desk) wait(t *testing.T, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); {
		if time.Now().After(deadline) {
			t.Fatal("not recorded")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A day of one app, recorded and then left paused: an hour from 10:00.
func deskWithAnHour(t *testing.T) *desk {
	t.Helper()
	dir := t.TempDir()
	writeSettings(t, dir, true)
	r := newRig(t, dir, nil)
	r.fill(activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}, "old notes": {Category: activity.Study}}},
		using("Editor", "", deskDay, 1800*time.Second), using("old notes", "", deskDay.Add(1800*time.Second), 1800*time.Second))
	return openDesk(t, dir, nil, true)
}

func TestCorrectionCalls(t *testing.T) {
	d := deskWithAnHour(t)
	path := filepath.Join(d.r.dir, correctionfile.FileName)
	refused := func(what string, code string, rev uint64, p CorrectionsPatch) {
		t.Helper()
		before, _ := os.ReadFile(path)
		total := d.total(t)
		_, e := d.s.local().CorrectionsUpdate(rev, p)
		if e == nil || e.Code != code {
			t.Fatal(what, e)
		}
		if code == ipc.CodeConflict && e.Extra["correctionsRev"] != d.rev(t) {
			t.Fatal(what, e.Extra)
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) || d.total(t) != total {
			t.Fatal(what, "changed something")
		}
	}
	rev, at := d.rev(t), deskDay.Unix()
	add := func(from, to int64, app string) CorrectionsPatch {
		return CorrectionsPatch{Add: &AddCorrection{Start: at + from, End: at + to, App: app}}
	}
	missing := int64(9)
	refused("beyond the present", ipc.CodeInvalid, rev, add(0, 3601, ""))
	refused("no time", ipc.CodeInvalid, rev, add(60, 60, ""))
	refused("backwards", ipc.CodeInvalid, rev, add(60, 50, ""))
	refused("too long", ipc.CodeInvalid, rev, add(-correction.MaxSeconds, 60, ""))
	refused("an app nobody knows", ipc.CodeInvalid, rev, add(0, 60, "nobody"))
	refused("no such correction", ipc.CodeInvalid, rev, CorrectionsPatch{Undo: &missing})
	refused("nothing", ipc.CodeBadRequest, rev, CorrectionsPatch{})
	refused("both", ipc.CodeBadRequest, rev, CorrectionsPatch{Add: add(0, 60, "").Add, Undo: &missing})
	refused("an old revision", ipc.CodeConflict, rev-1, add(0, 60, ""))
	d.fail.Store(true)
	refused("a failed write", ipc.CodeStorage, rev, add(0, 60, ""))
	d.fail.Store(false)

	// Up to the present, to an app that has no row: its category is what its
	// records have.
	got, e := d.add(t, 0, 600, "old notes")
	if e != nil || got.Rev != rev+1 || got.ID != 1 || d.total(t) != 3600 {
		t.Fatal(got, e, d.total(t))
	}
	res, e := d.s.ReadDay(t.Context(), deskDate, 1)
	if e != nil || len(res.Corrected) != 1 || res.Corrected[0] != (CorrectedPart{Start: at, End: at + 600, ID: 1, App: "old notes", Name: "old notes"}) ||
		res.Day.Snapshot.Unified.CategorySeconds[activity.Study] != 2400 {
		t.Fatal(res.Corrected, res.Day.Snapshot.Unified.CategorySeconds, e)
	}
	if st := d.s.Status(); st.CorrectionsRev != got.Rev {
		t.Fatal(st)
	}
	d.r.mu.Lock()
	changes := slices.Clone(d.r.chgs)
	d.r.mu.Unlock()
	if last := changes[len(changes)-1]; last.Start.Unix() != at || last.End.Unix() != at+600 || last.DataVersion > res.DataRev {
		t.Fatal("announced", last, res.DataRev)
	}
	if _, e := d.add(t, 300, 900, ""); e != nil || d.total(t) != 3000 {
		t.Fatal(e, d.total(t))
	}
	view, e := d.s.CorrectionsRead()
	if e != nil || view.State != "" || len(view.Corrections) != 2 || view.Corrections[0].Name != "old notes" ||
		view.Corrections[1].App != "" || view.Corrections[1].Name != "" ||
		view.Corrections[0].Made != d.now.Load() || view.Corrections[1].Made != d.now.Load()+1 {
		t.Fatal(view, e)
	}

	// Kept: another run shows the same.
	d.stop(t)
	d = openDesk(t, d.r.dir, nil, true)
	if d.total(t) != 3000 {
		t.Fatal(d.total(t))
	}
	undone, e := d.s.local().CorrectionsUpdate(d.rev(t), CorrectionsPatch{Undo: &view.Corrections[1].ID})
	if e != nil || undone.ID != 2 || d.total(t) != 3600 {
		t.Fatal(undone, e, d.total(t))
	}
	d.stop(t)
}

// Today while recording: the present is as far as a stretch reaches. What
// arrives late inside it is covered, what is recorded after it is not.
func TestCorrectingTodayWhileRecording(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, false)
	d := openDesk(t, dir, nil, false)
	defer d.stop(t)
	d.now.Store(deskDay.Unix() + 100)
	d.r.push(deskDay, 40)
	// Writes are made in batches: not every second is stored at once.
	d.wait(t, func() bool { return d.total(t) >= 20 })
	if _, e := d.add(t, 10, 100, ""); e != nil {
		t.Fatal(e)
	}
	if n := d.total(t); n > 11 {
		t.Fatal("left", n)
	}
	d.now.Store(deskDay.Unix() + 200)
	for i := 41; i <= 200; i++ {
		tick := uint64(100000 + (i+1000)*1000)
		d.r.feed.in <- observe.Sample{At: deskDay.Add(time.Duration(i) * time.Second), Tick: tick, Input: uint32(tick), App: "Editor"}
	}
	d.wait(t, func() bool { return d.total(t) >= 60 })
	res, e := d.s.ReadDay(t.Context(), deskDate, 1)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range res.Day.Snapshot.Unified.Timeline {
		if v.Start.Unix() < deskDay.Unix()+100 && v.End.Unix() > deskDay.Unix()+10 {
			t.Fatal("counted inside the stretch", v)
		}
	}
}

// Time given to another app has no website, and takes the category the app has
// now; a site's time outside the stretch is untouched.
func TestCorrectedTimeHasNoWebsite(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, true)
	r := newRig(t, dir, nil)
	r.fill(activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Other}, "Browser": {}},
		Domains: map[string]activity.Rule{"learn.example": {Category: activity.Study}}},
		using("Browser", "learn.example", deskDay, 600*time.Second))
	d := openDesk(t, dir, nil, true)
	defer d.stop(t)
	if _, e := d.add(t, 100, 400, "Editor"); e != nil {
		t.Fatal(e)
	}
	res, e := d.s.ReadDay(t.Context(), deskDate, 1)
	if e != nil {
		t.Fatal(e)
	}
	var got []string
	for _, v := range res.Day.Snapshot.Unified.Timeline {
		got = append(got, fmt.Sprint(v.App, " ", v.Domain, " ", v.Category, " ", v.End.Sub(v.Start).Seconds()))
	}
	// The row says what Editor is now, whatever its records were written with.
	want := []string{"Browser learn.example study 100", "Editor  work 300", "Browser learn.example study 200"}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestUnusableCorrectionsFile(t *testing.T) {
	for name, c := range map[string]struct {
		content, state string
		writable       bool
	}{
		"damaged": {`{"version":1,`, correctionfile.StateReset, true},
		"newer":   {`{"version":2,"corrections":[],"by":"later"}`, correctionfile.StateNewer, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeSettings(t, dir, true)
			r := newRig(t, dir, nil)
			r.fill(activity.Rules{Apps: map[string]activity.Rule{"Editor": {}}}, using("Editor", "", deskDay, time.Hour))
			path := filepath.Join(dir, correctionfile.FileName)
			if err := os.WriteFile(path, []byte(c.content), 0o600); err != nil {
				t.Fatal(err)
			}
			d := openDesk(t, dir, nil, true)
			defer d.stop(t)
			// Times show as recorded, and the program works.
			view, e := d.s.CorrectionsRead()
			if e != nil || view.State != c.state || len(view.Corrections) != 0 || d.total(t) != 3600 || d.s.Status().Corrections != c.state {
				t.Fatal(view, e, d.total(t))
			}
			_, e = d.add(t, 0, 60, "")
			if c.writable != (e == nil) || e != nil && e.Code != ipc.CodeStorage {
				t.Fatal(e)
			}
			kept, _ := filepath.Glob(path + ".bad-*")
			switch b, err := os.ReadFile(path); {
			case err != nil:
				t.Fatal(err)
			case c.writable && (len(kept) != 1 || !strings.Contains(string(b), `"start"`)):
				t.Fatal(kept, string(b))
			case !c.writable && (len(kept) != 0 || string(b) != c.content):
				t.Fatal(kept, string(b))
			}
			if _, e := d.s.DismissNotice("corrections", 0, 0); e != nil || d.s.Status().Corrections != "" {
				t.Fatal(e, d.s.Status())
			}
		})
	}
}

// At the bound a correction is refused, and nothing is dropped to make room.
func TestCorrectionsAreBounded(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, true)
	r := newRig(t, dir, nil)
	r.fill(activity.Rules{Apps: map[string]activity.Rule{"Editor": {}}}, using("Editor", "", deskDay, time.Hour))
	var full correction.List
	for i := range correction.MaxCount {
		full = append(full, correction.Correction{ID: int64(i + 1), Start: int64(i + 1), End: int64(i + 2), Made: int64(i + 2)})
	}
	store := &correctionfile.Store{Path: filepath.Join(dir, correctionfile.FileName)}
	if err := store.Save(full); err != nil {
		t.Fatal(err)
	}
	d := openDesk(t, dir, nil, true)
	defer d.stop(t)
	if _, e := d.add(t, 0, 60, ""); e == nil || e.Code != ipc.CodeTooLarge {
		t.Fatal(e)
	}
	if l, _ := store.Load(); len(l) != correction.MaxCount || d.total(t) != 3600 {
		t.Fatal(len(l), d.total(t))
	}
	first := full[0].ID
	if _, e := d.s.local().CorrectionsUpdate(d.rev(t), CorrectionsPatch{Undo: &first}); e != nil {
		t.Fatal(e)
	}
}

// Giving a merged app time that is partly its own already leaves that part as
// it was, under whichever of its names it was recorded; and merging or taking
// apart afterwards is followed.
func TestCorrectionKnowsTheMergedApp(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	from := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)
	rules := activity.Rules{Apps: map[string]activity.Rule{"chrome": {Category: activity.Study}, "Google Chrome": {Category: activity.Study}}}
	r.fill(rules, using("Google Chrome", "", from, 10*time.Minute), using("chrome", "learn.example", from.Add(20*time.Minute), time.Hour))
	d := r.unhurried()
	d.Zone = zone.Fixed(time.UTC)
	h := &history{r: r, s: r.run(d), loc: time.UTC, first: "2026-09-01", last: "2026-09-01"}
	r.waitPhase(Paused)
	t.Cleanup(func() {
		h.s.Stop()
		if _, ok := r.waitResult(5 * time.Second); !ok {
			t.Error("shutdown timeout")
		}
	})
	onSite := func() int64 {
		t.Helper()
		res, e := h.s.ReadDay(t.Context(), h.first, 1)
		if e != nil {
			t.Fatal(e)
		}
		var n int64
		for _, v := range res.Day.Snapshot.Unified.Timeline {
			if v.Domain == "learn.example" {
				n += v.End.Unix() - v.Start.Unix()
			}
		}
		return n
	}
	// 40 minutes of the hour on the site are given to the other name.
	at := from.Add(30 * time.Minute).Unix()
	h.correct(t, CorrectionsPatch{Add: &AddCorrection{Start: at, End: at + 2400, App: "Google Chrome"}})
	if n := onSite(); n != 1200 {
		t.Fatal("two apps", n)
	}
	before := h.s.Status().CorrectionsRev
	h.update(t, NamesPatch{Merge: &MergeNames{Head: "Google Chrome", Names: []string{"chrome"}}})
	if n := onSite(); n != 3600 || h.s.Status().CorrectionsRev == before {
		t.Fatal("one app", n, h.s.Status().CorrectionsRev)
	}
	// The list of apps counts it as the views do.
	list, e := h.s.NamesRead(t.Context(), false)
	if e != nil || list.Counted {
		t.Fatal("a count of before the merge is shown", list.Counted, e)
	}
	h.update(t, NamesPatch{Split: &SplitNames{Head: "Google Chrome"}})
	if n := onSite(); n != 1200 {
		t.Fatal("two again", n)
	}
	// A correction made while they are one.
	h.update(t, NamesPatch{Merge: &MergeNames{Head: "Google Chrome", Names: []string{"chrome"}}})
	h.correct(t, CorrectionsPatch{Add: &AddCorrection{Start: at, End: at + 600, App: "chrome"}})
	if n := onSite(); n != 3600 {
		t.Fatal("made while merged", n)
	}
}

// Several stretches are one change: made together and undone together, or
// not at all.
func TestCorrectionsTogether(t *testing.T) {
	d := deskWithAnHour(t)
	defer d.stop(t)
	at := deskDay.Unix()
	stretch := func(from, to int64) Stretch { return Stretch{Start: at + from, End: at + to} }
	patch := func(app string, first Stretch, more ...Stretch) CorrectionsPatch {
		return CorrectionsPatch{Add: &AddCorrection{Start: first.Start, End: first.End, App: app, More: more}}
	}
	rev := d.rev(t)
	for what, p := range map[string]CorrectionsPatch{
		"one of them beyond the present": patch("", stretch(0, 60), stretch(120, 3601)),
		"one of them empty":              patch("", stretch(0, 60), stretch(120, 120)),
	} {
		if _, e := d.s.local().CorrectionsUpdate(rev, p); e == nil || e.Code != ipc.CodeInvalid || d.total(t) != 3600 || d.rev(t) != rev {
			t.Fatal(what, e, d.total(t))
		}
	}
	missing := int64(1)
	for what, p := range map[string]CorrectionsPatch{
		"more without a first":  {UndoMore: []int64{1}},
		"more beside an add":    {Add: &AddCorrection{Start: at, End: at + 60}, UndoMore: []int64{1}},
		"too many to be made":   patch("", stretch(0, 1), make([]Stretch, MostTogether)...),
		"too many to be undone": {Undo: &missing, UndoMore: make([]int64, MostTogether)},
	} {
		if _, e := d.s.local().CorrectionsUpdate(rev, p); e == nil || e.Code != ipc.CodeBadRequest {
			t.Fatal(what, e)
		}
	}

	made, e := d.s.local().CorrectionsUpdate(rev, patch("old notes", stretch(0, 60), stretch(120, 180), stretch(300, 360)))
	if e != nil || made.Rev != rev+1 || made.ID != 1 || !slices.Equal(made.More, []int64{2, 3}) {
		t.Fatal(made, e)
	}
	taken, e := d.s.local().CorrectionsUpdate(made.Rev, patch("", stretch(600, 660), stretch(720, 780)))
	if e != nil || d.total(t) != 3480 {
		t.Fatal(taken, e, d.total(t))
	}
	view, e := d.s.CorrectionsRead()
	if e != nil || len(view.Corrections) != 5 || view.Corrections[0].Made != view.Corrections[2].Made {
		t.Fatal(view, e)
	}
	// Two changes of one second are still two: each has its own moment.
	if view.Corrections[3].Made != view.Corrections[4].Made || view.Corrections[3].Made == view.Corrections[2].Made {
		t.Fatal(view.Corrections)
	}
	d.r.mu.Lock()
	var announced []int64
	for _, c := range d.r.chgs[len(d.r.chgs)-2:] {
		announced = append(announced, c.Start.Unix()-at)
	}
	d.r.mu.Unlock()
	if !slices.Equal(announced, []int64{600, 720}) {
		t.Fatal("announced", announced)
	}

	// One that is not there: none is undone.
	if _, e := d.s.local().CorrectionsUpdate(d.rev(t), CorrectionsPatch{Undo: &made.ID, UndoMore: []int64{99}}); e == nil || e.Code != ipc.CodeInvalid || d.total(t) != 3480 {
		t.Fatal(e, d.total(t))
	}
	undone, e := d.s.local().CorrectionsUpdate(d.rev(t), CorrectionsPatch{Undo: &made.ID, UndoMore: made.More})
	if e != nil || undone.ID != 1 || !slices.Equal(undone.More, []int64{2, 3}) || d.total(t) != 3480 {
		t.Fatal(undone, e, d.total(t))
	}
	res, e := d.s.ReadDay(t.Context(), deskDate, 1)
	if e != nil || len(res.Corrected) != 2 || res.Corrected[0].Was == "" || res.Corrected[0].Was != res.Corrected[1].Was {
		t.Fatal(res.Corrected, e)
	}
	if _, e := d.s.local().CorrectionsUpdate(d.rev(t), CorrectionsPatch{Undo: &taken.ID, UndoMore: taken.More}); e != nil || d.total(t) != 3600 {
		t.Fatal(e, d.total(t))
	}
}
