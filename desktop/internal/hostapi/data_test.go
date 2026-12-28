package hostapi

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/backup"
	"ohmytai/desktop/internal/dataops"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/recovery"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/swap"
)

// The data jobs through the pipe, on a real supervisor and a real Store.

var dataRules = activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}, "Chat": {Category: activity.Communication}}}

type library struct {
	*env
	t      *testing.T
	layout paths.Layout
	page   *client
	out    string // where the user's files go
	jobs   *dataops.Service
}

type setup struct {
	consented, paused bool
	loc               *time.Location
	// Before the background starts, on an empty data directory.
	before func(dir string)
}

// open starts a background on dir with the data jobs, as bg wires them.
func open(t *testing.T, dir string, o setup) *library {
	t.Helper()
	return openWith(t, dir, o, nil)
}

func openWith(t *testing.T, dir string, o setup, change func(*supervisor.Deps)) *library {
	t.Helper()
	if o.loc == nil {
		o.loc = time.UTC
	}
	l := &library{t: t, layout: paths.In(dir), out: t.TempDir()}
	if o.consented {
		s := settings.Default()
		s.Mode = settings.Selected
		s.Consent = settings.Consent{Granted: true, At: "2026-03-01T00:00:00Z", TextVersion: settings.ConsentTextVersion}
		s.Paused = o.paused
		s.Apps = []settings.App{{Exe: "editor.exe", Name: "Editor", Category: "Work"}, {Exe: "chat.exe", Name: "Chat", Category: "Communication"}}
		if err := (settings.State{Dir: l.layout.State}).WriteLastExit(settings.LastExit{Reason: "ok", At: s.Consent.At}); err != nil {
			t.Fatal(err)
		}
		if _, err := (&settings.Store{Path: l.layout.Settings}).Save(s); err != nil {
			t.Fatal(err)
		}
	}
	if o.before != nil {
		o.before(dir)
	}
	sw := swap.Swapper{Dir: dir}
	zone := o.loc
	l.jobs = &dataops.Service{Layout: l.layout, Zone: func() *time.Location { return zone }, Now: time.Now}
	l.env = startWith(t, dir, false, o.loc, func(d *supervisor.Deps) {
		d.Settings = &settings.Store{Path: l.layout.Settings, Categories: l.layout.Categories}
		d.Resume = func() error {
			l.jobs.Clean()
			return sw.Resume()
		}
		d.Recover = func(ctx context.Context) (bool, error) {
			return recovery.Run(ctx, sw, filepath.Base(l.layout.DB), time.Now())
		}
		if change != nil {
			change(d)
		}
	})
	l.jobs.Host = l.sup
	l.api.Data = l.jobs
	t.Cleanup(l.jobs.Close)
	l.page = l.dial(ipc.RoleUI)
	return l
}

func (l *library) job(method string, params map[string]any) dataops.Status {
	l.t.Helper()
	raw, e := l.page.call(l.t, method, params)
	if e != nil {
		l.t.Fatal(method, e)
	}
	var st dataops.Status
	if err := json.Unmarshal(raw, &st); err != nil {
		l.t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); st.State == dataops.Running; {
		if time.Now().After(end) {
			l.t.Fatal(method, "still running")
		}
		time.Sleep(5 * time.Millisecond)
		raw, e := l.page.call(l.t, "data.status", nil)
		if e != nil {
			l.t.Fatal(e)
		}
		st = dataops.Status{}
		if err := json.Unmarshal(raw, &st); err != nil {
			l.t.Fatal(err)
		}
	}
	return st
}

func (l *library) done(method string, params map[string]any) dataops.Status {
	l.t.Helper()
	st := l.job(method, params)
	if st.State != dataops.Done {
		l.t.Fatal(method, st)
	}
	return st
}

func (l *library) restore(path string) dataops.Status {
	l.t.Helper()
	found := l.done("data.inspect", map[string]any{"path": path})
	return l.job("data.restore", map[string]any{"token": found.Token})
}

// record stores intervals directly, before the background opens the file.
func record(t *testing.T, db string, events ...activity.Event) {
	t.Helper()
	st, err := activity.Open(db, dataRules)
	if err != nil {
		t.Fatal(err)
	}
	for len(events) > 0 {
		n := min(len(events), 500)
		if err := st.Record(t.Context(), events[:n]...); err != nil {
			t.Fatal(err)
		}
		events = events[n:]
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

func use(app string, from time.Time, d time.Duration) activity.Event {
	return activity.Event{Start: from, End: from.Add(d), App: app, State: activity.Active}
}

func dump(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT start_s, end_s, kind, stop_reason, app, category FROM spans ORDER BY start_s")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out strings.Builder
	for rows.Next() {
		var a, b, k, r int64
		var app, c string
		if err := rows.Scan(&a, &b, &k, &r, &app, &c); err != nil {
			t.Fatal(err)
		}
		out.WriteString(strings.Join([]string{strconv.FormatInt(a, 10), strconv.FormatInt(b, 10), strconv.FormatInt(k, 10), app, c}, " ") + "\n")
	}
	return out.String()
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "(none)"
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var day = time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)

const lookA = `{"version":1,"mode":"dusk","day":{"hue":1,"rich":2,"pane":"#000000"},"night":{"hue":3,"rich":4,"pane":"#000000"}}`

func TestBackupAndRestoreRoundTrip(t *testing.T) {
	l := open(t, t.TempDir(), setup{consented: true, before: func(dir string) {
		record(t, paths.In(dir).DB, use("Editor", day, 10*time.Minute), use("Chat", day.Add(20*time.Minute), 5*time.Minute))
		os.WriteFile(paths.In(dir).Look, []byte(lookA), 0o600)
	}})
	l.waitPhase(supervisor.Recording)
	// A category of the user's own, so that both settings files matter.
	rev := l.sup.Status().SettingsRev
	if _, e := l.sup.SettingsUpdate(rev, supervisor.Patch{Category: &supervisor.CategoryEdit{Action: "add", ID: "k00000001", Name: "写代码", Colour: "teal", Apps: []string{"editor.exe"}}}); e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(l.out, "copy"+backup.Extension)
	l.done("data.backup", map[string]any{"path": target})
	rows, look := dump(t, l.layout.DB), read(t, l.layout.Look)
	before := l.sup.Status()
	got, _ := l.sup.SettingsGet()

	// Everything changes afterwards.
	if _, e := l.sup.SettingsUpdate(l.sup.Status().SettingsRev, supervisor.Patch{Category: &supervisor.CategoryEdit{Action: "remove", ID: "k00000001"}}); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(l.layout.Look, []byte(strings.Replace(lookA, `"dusk"`, `"night"`, 1)), 0o600)

	found := l.done("data.inspect", map[string]any{"path": target})
	if found.From != "2026-03-10" || found.To != "2026-03-10" || found.Token == "" || found.Created == "" {
		t.Fatal(found)
	}
	st := l.job("data.restore", map[string]any{"token": found.Token})
	if st.State != dataops.Done {
		t.Fatal(st)
	}
	after := l.waitPhase(supervisor.Recording)
	if after.StoreGen <= before.StoreGen || after.Paused || !after.Consent {
		t.Fatal(after)
	}
	restored, _ := l.sup.SettingsGet()
	restored.Settings.Rev, got.Settings.Rev = 0, 0
	a, _ := json.Marshal(got.Settings)
	b, _ := json.Marshal(restored.Settings)
	if string(a) != string(b) {
		t.Fatal(string(a), string(b))
	}
	if dump(t, l.layout.DB) != rows || read(t, l.layout.Look) != look {
		t.Fatal("not the same data")
	}
	// The safety backup of what was replaced, and nothing left behind.
	safety, _ := filepath.Glob(filepath.Join(l.layout.Backups, "auto-*"+backup.Extension))
	if len(safety) != 1 {
		t.Fatal(safety)
	}
	for _, left := range []string{"swap", "transfer/restore", "transfer/backup"} {
		if _, err := os.Lstat(filepath.Join(l.layout.Dir, left)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("left", left, err)
		}
	}
	// A token restores once.
	if st := l.job("data.restore", map[string]any{"token": found.Token}); st.State != dataops.Failed || st.Code != "expired" {
		t.Fatal(st)
	}
	// And recording goes on.
	at := time.Now().Add(-time.Minute).Truncate(time.Second)
	for i := range 20 {
		l.feed.in <- idleSample(at, i)
	}
}

func TestRestoreNeverGrantsOrResumes(t *testing.T) {
	// A backup taken while recording.
	from := open(t, t.TempDir(), setup{consented: true, before: func(dir string) {
		record(t, paths.In(dir).DB, use("Editor", day, time.Hour))
	}})
	from.waitPhase(supervisor.Recording)
	target := filepath.Join(from.out, "copy"+backup.Extension)
	from.done("data.backup", map[string]any{"path": target})

	t.Run("paused stays paused", func(t *testing.T) {
		l := open(t, t.TempDir(), setup{consented: true, paused: true})
		l.waitPhase(supervisor.Paused)
		if st := l.restore(target); st.State != dataops.Done {
			t.Fatal(st)
		}
		st := l.waitPhase(supervisor.Paused)
		if !st.Paused || dump(t, l.layout.DB) != dump(t, from.layout.DB) {
			t.Fatal(st)
		}
	})
	t.Run("without consent nothing records", func(t *testing.T) {
		l := open(t, t.TempDir(), setup{})
		l.waitPhase(supervisor.ConsentNeeded)
		if st := l.restore(target); st.State != dataops.Done {
			t.Fatal(st)
		}
		st := l.waitPhase(supervisor.ConsentNeeded)
		set, _ := l.sup.SettingsGet()
		if st.Consent || !st.Paused || set.Settings.Consent.Granted || set.Settings.Autostart || len(set.Settings.Apps) != 2 {
			t.Fatal(st, set)
		}
		if dump(t, l.layout.DB) != dump(t, from.layout.DB) {
			t.Fatal("data missing")
		}
	})
}

func TestDataRefusals(t *testing.T) {
	l := open(t, t.TempDir(), setup{consented: true})
	l.waitPhase(supervisor.Recording)
	code := func(method string, params map[string]any, want string) {
		t.Helper()
		if st := l.job(method, params); st.State != dataops.Failed || st.Code != want {
			t.Fatal(method, params, st)
		}
	}
	code("data.backup", map[string]any{"path": "relative"}, "bad_path")
	code("data.backup", map[string]any{"path": filepath.Join(l.layout.Dir, "ohmytai.db")}, "inside")
	code("data.backup", map[string]any{"path": filepath.Join(l.layout.Dir, "state", "x")}, "inside")
	code("data.export", map[string]any{"path": l.layout.Settings, "from": "2026-03-01", "to": "2026-03-02", "kind": "daily"}, "inside")
	code("data.export", map[string]any{"path": filepath.Join(l.out, "x.csv"), "from": "2026-03-02", "to": "2026-03-01", "kind": "daily"}, "bad_request")
	code("data.export", map[string]any{"path": filepath.Join(l.out, "x.csv"), "from": "2026-03-01", "to": "2026-03-02", "kind": "all"}, "bad_request")
	code("data.backup", map[string]any{"path": filepath.Join(l.out, "none", "x")}, "missing")
	code("data.inspect", map[string]any{"path": filepath.Join(l.out, "none")}, "missing")
	code("data.restore", map[string]any{"token": "nothing"}, "expired")
	bad := filepath.Join(l.out, "bad"+backup.Extension)
	os.WriteFile(bad, []byte(strings.Repeat("x", 500)), 0o600)
	code("data.inspect", map[string]any{"path": bad}, "foreign")
	if st := l.sup.Status(); st.Phase != supervisor.Recording || st.StoreGen != 1 {
		t.Fatal("disturbed", st)
	}
}

// A restore that cannot finish leaves the data as it was and recording on.
func TestRestoreThatFails(t *testing.T) {
	from := open(t, t.TempDir(), setup{consented: true, before: func(dir string) {
		record(t, paths.In(dir).DB, use("Editor", day, time.Hour))
	}})
	from.waitPhase(supervisor.Recording)
	target := filepath.Join(from.out, "copy"+backup.Extension)
	from.done("data.backup", map[string]any{"path": target})

	l := open(t, t.TempDir(), setup{consented: true, before: func(dir string) {
		record(t, paths.In(dir).DB, use("Chat", day, time.Minute))
		// A file where the automatic backups belong: none can be made.
		os.WriteFile(paths.In(dir).Backups, []byte("x"), 0o600)
	}})
	l.waitPhase(supervisor.Recording)
	rows, set := dump(t, l.layout.DB), read(t, l.layout.Settings)
	if st := l.restore(target); st.State != dataops.Failed {
		t.Fatal(st)
	}
	l.waitPhase(supervisor.Recording)
	if dump(t, l.layout.DB) != rows || read(t, l.layout.Settings) != set {
		t.Fatal("changed")
	}
}

// What a kill left half replaced is finished before anything is read.
func TestStartFinishesAReplacement(t *testing.T) {
	l := open(t, t.TempDir(), setup{consented: true, before: func(dir string) {
		layout := paths.In(dir)
		record(t, layout.DB, use("Chat", day, time.Minute))
		// An unpacked backup nobody restored.
		if err := os.MkdirAll(filepath.Join(dir, "transfer", "restore"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "transfer", "restore", "ohmytai.db"), []byte("left"), 0o600); err != nil {
			t.Fatal(err)
		}
		sw := swap.Swapper{Dir: dir}
		work, err := sw.Stage()
		if err != nil {
			t.Fatal(err)
		}
		record(t, filepath.Join(work, "ohmytai.db"), use("Editor", day, time.Hour))
		sw.Fault = func(step string) error {
			if step == "place ohmytai.db" {
				panic("killed")
			}
			return nil
		}
		defer func() {
			if recover() == nil {
				t.Fatal("not killed")
			}
			if _, err := os.Lstat(layout.DB); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("expected the gap", err)
			}
		}()
		sw.Replace([]swap.Change{{Name: "ohmytai.db"}})
	}})
	l.waitPhase(supervisor.Recording)
	if got := dump(t, l.layout.DB); !strings.Contains(got, "Editor") || strings.Contains(got, "Chat") {
		t.Fatal(got)
	}
	if _, err := os.Lstat(filepath.Join(l.layout.Dir, "transfer")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("work files left", err)
	}
}

// A power cut during a commit: the next start recovers and records on.
func TestStartRecoversAJournal(t *testing.T) {
	var rows string
	l := open(t, t.TempDir(), setup{consented: true, before: func(dir string) {
		db := paths.In(dir).DB
		var events []activity.Event
		for i := range 2000 {
			events = append(events, use("Editor", day.Add(time.Duration(i)*20*time.Second), 10*time.Second))
		}
		from := filepath.Join(t.TempDir(), "ohmytai.db")
		record(t, from, events...)
		rows = dump(t, from)
		raw, err := sql.Open("sqlite", from)
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()
		raw.SetMaxOpenConns(1)
		if _, err := raw.Exec("PRAGMA cache_size=1; BEGIN; DELETE FROM spans WHERE start_s % 3 = 0; UPDATE spans SET end_s = end_s + 1"); err != nil {
			t.Fatal(err)
		}
		for _, suffix := range []string{"", "-journal"} {
			os.WriteFile(db+suffix, []byte(read(t, from+suffix)), 0o600)
		}
		raw.Exec("ROLLBACK")
	}})
	st := l.waitPhase(supervisor.Recording)
	if !st.Recovered {
		t.Fatal(st)
	}
	if got := dump(t, l.layout.DB); got != rows {
		t.Fatal("recovered rows differ")
	}
}

// What cannot be recovered is left as it is, and recording stays stopped.
func TestStartLeavesWhatItCannotRecover(t *testing.T) {
	var database, journal = "SQLite format 3\x00" + strings.Repeat("?", 600), "?"
	l := open(t, t.TempDir(), setup{consented: true, before: func(dir string) {
		os.WriteFile(paths.In(dir).DB, []byte(database), 0o600)
		os.WriteFile(paths.In(dir).DB+"-journal", []byte(journal), 0o600)
	}})
	st := l.waitPhase(supervisor.RecoveryNeed)
	if st.Recovered || read(t, l.layout.DB) != database || read(t, l.layout.DB+"-journal") != journal {
		t.Fatal(st)
	}
	// There is nothing to back up; a backup can be restored over it.
	if _, e := l.page.call(t, "data.backup", map[string]any{}); e == nil || e.Code != ipc.CodeUnavailable {
		t.Fatal(e)
	}
}

// records reads the CSV after its byte order mark.
func records(t *testing.T, path string) [][]string {
	t.Helper()
	body, ok := strings.CutPrefix(read(t, path), "\ufeff")
	if !ok || !strings.Contains(body, "\r\n") {
		t.Fatal("not for Excel")
	}
	r := csv.NewReader(strings.NewReader(body))
	out, err := r.ReadAll()
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	return out
}

// The export adds up to what the day, week and month views count: across
// midnight, a change of the clocks, idle time and video.
func TestExportMatchesTheViews(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no time zone data")
	}
	at := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, berlin) }
	l := open(t, t.TempDir(), setup{consented: true, loc: berlin, before: func(dir string) {
		idle := func(app string, from time.Time, d time.Duration) activity.Event {
			return activity.Event{Start: from, End: from.Add(d), App: app, State: activity.Idle}
		}
		video := func(app string, from time.Time, d time.Duration) activity.Event {
			return activity.Event{Start: from, End: from.Add(d), App: app, State: activity.ForegroundVideo}
		}
		record(t, paths.In(dir).DB,
			// The clocks go forward on 29 March 2026.
			use("Editor", at(2026, 3, 28, 23, 30), time.Hour),
			use("Chat", at(2026, 3, 29, 1, 30), time.Hour),
			// Short idle counts, long idle is taken off.
			use("Editor", at(2026, 3, 30, 9, 0), 10*time.Minute), idle("Editor", at(2026, 3, 30, 9, 10), 2*time.Minute),
			use("Editor", at(2026, 3, 30, 9, 12), time.Minute), idle("Editor", at(2026, 3, 30, 9, 13), 20*time.Minute),
			video("Chat", at(2026, 3, 30, 10, 0), 30*time.Minute),
			// And back on 25 October.
			use("Editor", at(2026, 10, 25, 1, 0), 3*time.Hour),
		)
	}})
	l.waitPhase(supervisor.Recording)
	intervals, daily := filepath.Join(l.out, "intervals.csv"), filepath.Join(l.out, "daily.csv")
	os.WriteFile(daily, []byte("older"), 0o600)
	params := func(path, kind string) map[string]any {
		return map[string]any{"path": path, "from": "2026-03-01", "to": "2026-10-31", "kind": kind}
	}
	if st := l.done("data.export", params(intervals, "intervals")); st.Done != st.Total || st.Total != 245 {
		t.Fatal(st)
	}
	l.done("data.export", params(daily, "daily"))

	sums := func(path string, date, app, seconds int) map[string]int64 {
		out := map[string]int64{}
		for _, row := range records(t, path)[1:] {
			n, err := strconv.ParseInt(row[seconds], 10, 64)
			if err != nil {
				t.Fatal(row)
			}
			out[row[date]+" "+row[app]] += n
		}
		return out
	}
	views := map[string]int64{}
	rev := l.zone(t)
	for d := at(2026, 3, 1, 12, 0); !d.After(at(2026, 10, 31, 12, 0)); d = d.AddDate(0, 0, 1) {
		date := d.Format(time.DateOnly)
		got, e := l.sup.ReadDay(t.Context(), date, rev)
		if e != nil {
			t.Fatal(date, e)
		}
		for _, u := range got.Day.Snapshot.AppsRanking {
			views[date+" "+u.Name] += u.Seconds
		}
	}
	// The week and month views take their numbers from days.read.
	many := map[string]int64{}
	for to := "2026-10-31"; to >= "2026-03-01"; {
		res, e := l.sup.ReadDays(t.Context(), "2026-03-01", to, rev)
		if e != nil {
			t.Fatal(e)
		}
		for _, d := range res.Days {
			for i := 0; i < len(d.Uses); i += 4 {
				many[d.Date+" "+res.Targets[d.Uses[i]].Name] += d.Uses[i+3]
			}
		}
		from, _ := time.Parse(time.DateOnly, res.From)
		to = from.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	for name, got := range map[string]map[string]int64{"intervals": sums(intervals, 0, 3, 5), "daily": sums(daily, 0, 1, 3), "days.read": many} {
		if len(got) != len(views) {
			t.Fatal(name, got, views)
		}
		for k, v := range views {
			if got[k] != v {
				t.Fatal(name, k, got[k], v)
			}
		}
	}
	// What the numbers are, spelled out.
	for k, want := range map[string]int64{"2026-03-28 Editor": 1800, "2026-03-29 Editor": 1800, "2026-03-29 Chat": 3600, "2026-03-30 Editor": 780, "2026-03-30 Chat": 1800, "2026-10-25 Editor": 3 * 3600} {
		if views[k] != want {
			t.Fatal(k, views[k], want)
		}
	}
	rows := records(t, intervals)
	if !slices.Equal(rows[0], []string{"日期", "开始", "结束", "应用", "分类", "秒", "时区", "网站"}) {
		t.Fatal(rows[0])
	}
	has := func(want ...string) {
		t.Helper()
		if !slices.ContainsFunc(rows, func(r []string) bool { return slices.Equal(r, want) }) {
			t.Fatal("no row", want, rows)
		}
	}
	has("2026-03-28", "23:30:00", "24:00:00", "Editor", "工作", "1800", "Europe/Berlin UTC+01:00", "")
	has("2026-03-29", "01:30:00", "03:30:00", "Chat", "沟通", "3600", "Europe/Berlin UTC+01:00/UTC+02:00", "")
}

// zone is the revision the views read under.
func (l *library) zone(t *testing.T) uint64 {
	t.Helper()
	raw, e := l.page.call(t, "zone.get", nil)
	if e != nil {
		t.Fatal(e)
	}
	var v struct {
		ZoneRev uint64 `json:"zoneRev"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v.ZoneRev
}
