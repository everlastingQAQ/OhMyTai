package supervisor

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/zone"
)

// fill writes events into the rig's database before the background opens it.
func (r *rig) fill(rules activity.Rules, events ...activity.Event) {
	r.t.Helper()
	st, err := activity.Open(filepath.Join(r.dir, "ohmytai.db"), rules)
	if err != nil {
		r.t.Fatal(err)
	}
	for part := range slices.Chunk(events, 200) {
		if err := st.Record(r.t.Context(), part...); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		r.t.Fatal(err)
	}
}

func using(app, domain string, start time.Time, d time.Duration) activity.Event {
	return activity.Event{Start: start, End: start.Add(d), App: app, Domain: domain, State: activity.Active}
}

type usedAt struct {
	date, target, category string
	hour                   int64
}

// spread adds up answers by day, name, category and hour.
func spread(t *testing.T, all map[usedAt]int64, r DaysResult) {
	t.Helper()
	for _, d := range r.Days {
		var used, run int64
		for u := range slices.Chunk(d.Uses, 4) {
			target := r.Targets[u[0]]
			all[usedAt{d.Date, target.Kind + ":" + target.Name, string(r.Categories[u[1]]), u[2]}] += u[3]
			used += u[3]
		}
		for v := range slices.Chunk(d.Runs, 3) {
			run += v[2]
		}
		if used != run || used == 0 {
			t.Fatal("stretches and uses differ", d)
		}
	}
}

// Three weeks around a clock change, in a zone west of Greenwich: whatever
// days.read says has to agree with day.read, in one answer or in many.
func TestManyDaysAgreeWithSingleDays(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	rules := activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}, "Chat": {Category: activity.Communication}, "Browser": {Category: activity.Other}},
		Domains: map[string]activity.Rule{"learn.example": {Category: activity.Study}}}
	names := []string{"Editor", "Chat", "Browser", "Browser"}
	// The clocks go back on this day: the hour after one comes twice.
	back := time.Date(2026, 11, 1, 0, 30, 0, 0, loc)
	events := []activity.Event{using("Editor", "", back, 90*time.Minute), using("Chat", "", back.Add(90*time.Minute), 30*time.Minute)}
	for i, start := 0, time.Date(2026, 10, 20, 3, 17, 0, 0, loc); start.Before(time.Date(2026, 11, 9, 0, 0, 0, 0, loc)); i++ {
		if next := back.Add(3 * time.Hour); start.Before(next) && start.After(back.Add(-time.Hour)) {
			start = next
		}
		d := time.Duration(40+(i*397)%2900) * time.Second
		domain := ""
		if i%4 == 3 {
			domain = "learn.example"
		}
		events = append(events, using(names[i%4], domain, start, d))
		start = start.Add(d + time.Duration((i*i*61)%1100)*time.Second)
		if i%30 == 29 {
			start = start.Add(31 * time.Hour) // some days stay empty
		}
	}
	r.fill(rules, events...)
	d := r.deps()
	d.Zone = zone.Fixed(loc)
	s := r.run(d)
	r.waitPhase(Paused)
	const from, to = "2026-10-15", "2026-11-12"

	want, days := map[usedAt]int64{}, map[string]dayview.Day{}
	for day, _ := time.Parse(time.DateOnly, from); day.Format(time.DateOnly) <= to; day = day.AddDate(0, 0, 1) {
		date := day.Format(time.DateOnly)
		one, e := s.ReadDay(t.Context(), date, 1)
		if e != nil {
			t.Fatal(e)
		}
		days[date] = one.Day
		for i, v := range one.Day.Snapshot.Unified.Timeline {
			target := one.Day.Targets[one.Day.Keys.Unified[i]]
			for at := v.Start; at.Before(v.End); at = at.Add(time.Second) {
				want[usedAt{date, target.Kind + ":" + target.Name, string(v.Category), int64(at.In(loc).Hour())}]++
			}
		}
	}
	if len(want) < 100 {
		t.Fatal("too little to compare", len(want))
	}

	// Without a share of time every answer holds one day.
	parts, answers := map[usedAt]int64{}, 0
	for end := to; end >= from; answers++ {
		part, e := s.ReadDays(t.Context(), from, end, 1)
		if e != nil || part.From != end || len(part.Days) > 1 {
			t.Fatal(part.From, end, len(part.Days), e)
		}
		spread(t, parts, part)
		day, _ := time.Parse(time.DateOnly, end)
		end = day.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	if answers != 29 || !reflect.DeepEqual(parts, want) {
		t.Fatal("single days", answers, len(parts), len(want))
	}

	s.d.T.ReadShare = time.Minute
	all, e := s.ReadDays(t.Context(), from, to, 1)
	if e != nil || all.From != from || all.StoreGen != 1 || all.ZoneRev != 1 {
		t.Fatal(all, e)
	}
	whole := map[usedAt]int64{}
	spread(t, whole, all)
	if !reflect.DeepEqual(whole, want) {
		t.Fatal("one answer differs")
	}
	previous := "9999"
	for _, sum := range all.Days {
		u := days[sum.Date].Snapshot.Unified
		var hours [24]int64
		for v := range slices.Chunk(sum.Uses, 4) {
			hours[v[2]] += v[3]
		}
		if sum.Date >= previous || hours != u.HourlySeconds {
			t.Fatal("order or hours", sum.Date, previous, hours, u.HourlySeconds)
		}
		previous = sum.Date
	}
	if u := days["2026-11-01"].Snapshot.Unified; u.HourlySeconds[1] <= 3600 {
		t.Fatal("no repeated hour in the sample", u.HourlySeconds)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}

func TestStretchesOfUse(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	midnight := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	r.fill(activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}, "Chat": {Category: activity.Communication}}},
		using("Editor", "", midnight.Add(-20*time.Minute), 30*time.Minute), // over midnight
		using("Chat", "", midnight.Add(10*time.Minute+299*time.Second), time.Minute),
		using("Editor", "", midnight.Add(16*time.Minute+299*time.Second), time.Minute)) // exactly five minutes later
	d := r.deps()
	d.T.ReadShare = time.Minute
	s := r.run(d)
	r.waitPhase(Paused)
	got, e := s.ReadDays(t.Context(), "2026-11-28", "2026-12-04", 1)
	if e != nil || got.From != "2026-11-28" || len(got.Days) != 2 {
		t.Fatal(got, e)
	}
	if d := got.Days[0]; d.Date != "2026-12-02" || !slices.Equal(d.Runs, []int64{0, 959, 660, 1259, 1319, 60}) {
		t.Fatal(d)
	}
	if d := got.Days[1]; d.Date != "2026-12-01" || !slices.Equal(d.Runs, []int64{85200, 86400, 1200}) || !slices.Equal(d.Uses, []int64{0, 0, 23, 1200}) {
		t.Fatal(d)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}

// An old record whose name someone has given to another app since is told
// apart even where the other one was not used.
func TestManyDaysKeepOldNamesApart(t *testing.T) {
	r := newRig(t, "", nil)
	cfg := authorizedScope()
	cfg.Paused = true
	cfg.Apps = []settings.App{{Exe: "new.exe", Name: "旧名称", Category: "Study", Policy: "Standard", Source: "user", Record: "New"}}
	rules := rulesFor(cfg)
	rules.Apps["旧名称"] = activity.Rule{Category: activity.Work}
	midnight := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	r.fill(rules, using("旧名称", "", midnight.Add(time.Hour), time.Minute), using("New", "", midnight.Add(25*time.Hour), time.Minute))
	writeSettings(t, r.dir, true)
	if _, err := (&settings.Store{Path: filepath.Join(r.dir, "settings.json")}).Save(cfg); err != nil {
		t.Fatal(err)
	}
	s := r.run(r.deps())
	r.waitPhase(Paused)
	for date, want := range map[string]string{"2026-12-01": "旧名称 历史", "2026-12-02": "旧名称"} {
		if got, e := s.ReadDays(t.Context(), date, date, 1); e != nil || len(got.Targets) != 1 || got.Targets[0].Name != want {
			t.Fatal(date, got.Targets, e)
		}
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}

func TestManyDaysErrorsAndPartAnswers(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	d := r.deps()
	d.T.ReadShare = time.Minute
	fail := map[string]error{}
	reads := 0
	d.ReadDay = func(ctx context.Context, st *activity.Store, date string, loc *time.Location) (dayview.Day, uint64, error) {
		reads++
		if err := fail[date]; err != nil {
			return dayview.Day{}, 0, err
		}
		day, _, err := dayview.ReadDayVersioned(ctx, st, date, loc)
		return day, uint64(100 + reads), err
	}
	s := r.run(d)
	r.waitPhase(Paused)
	for _, q := range []struct {
		from, to string
		rev      uint64
		code     string
	}{
		{"2026-12-01", "2026-11-30", 1, ipc.CodeBadDate}, {"2026-2-1", "2026-12-01", 1, ipc.CodeBadDate}, {"2026-12-01", "2026-12-32", 1, ipc.CodeBadDate},
		{"", "2026-12-01", 1, ipc.CodeBadDate}, {"2026-12-01", "2026-12-02", 2, ipc.CodeZoneStale},
	} {
		if got, e := s.ReadDays(t.Context(), q.from, q.to, q.rev); e == nil || e.Code != q.code || got.Days != nil {
			t.Fatal(q, got, e)
		}
	}
	if reads != 0 {
		t.Fatal("read for a refused question")
	}
	// A skipped day counts as covered; the first read tells how new all are.
	fail["2026-12-03"] = dayview.ErrDate
	if got, e := s.ReadDays(t.Context(), "2026-12-01", "2026-12-04", 1); e != nil || got.From != "2026-12-01" || got.DataRev != 101 || len(got.Days) != 0 {
		t.Fatal(got, e)
	}
	// What was read before a passing fault still counts; alone it is an error.
	fail["2026-12-02"] = activity.ErrBusy
	if got, e := s.ReadDays(t.Context(), "2026-12-01", "2026-12-04", 1); e != nil || got.From != "2026-12-03" {
		t.Fatal(got, e)
	}
	if _, e := s.ReadDays(t.Context(), "2026-12-01", "2026-12-02", 1); e == nil || e.Code != ipc.CodeBusy || !e.Retry {
		t.Fatal(e)
	}
	// A database that cannot be read is no passing fault.
	fail["2026-12-02"] = activity.ErrIncompatible
	if _, e := s.ReadDays(t.Context(), "2026-12-01", "2026-12-04", 1); e == nil || e.Code != ipc.CodeIncompatible {
		t.Fatal(e)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
	if _, e := s.ReadDays(t.Context(), "2026-12-01", "2026-12-04", 1); e == nil || e.Code != ipc.CodeUnavailable {
		t.Fatal(e)
	}
}

// Days read before the rules or the zone changed never mix with later ones.
func TestManyDaysStopAtChanges(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, true)
	d := r.deps()
	d.T.ReadShare = time.Minute
	loc := time.UTC
	d.Zone = zone.New(func() (string, *time.Location, error) { return loc.String(), loc, nil })
	change := func() {}
	d.ReadDay = func(ctx context.Context, st *activity.Store, date string, l *time.Location) (dayview.Day, uint64, error) {
		if date == "2026-12-02" {
			change()
		}
		return dayview.ReadDayVersioned(ctx, st, date, l)
	}
	s := r.run(d)
	r.waitPhase(Paused)
	change = func() { loc = time.FixedZone("east", 8*3600); d.Zone.Check() }
	if got, e := s.ReadDays(t.Context(), "2026-12-01", "2026-12-04", 1); e == nil || e.Code != ipc.CodeZoneStale || got.Days != nil {
		t.Fatal(got, e)
	}
	change = func() { s.mu.Lock(); s.gen++; s.mu.Unlock() }
	if got, e := s.ReadDays(t.Context(), "2026-12-01", "2026-12-04", 2); e == nil || e.Code != ipc.CodeUnavailable || got.Days != nil {
		t.Fatal(got, e)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}

// A site's time names the app it was looked at in, as that app is called: the
// window files it under the category that app is in now. The same site in two
// browsers stays two.
func TestSitesSayWhichApp(t *testing.T) {
	r := newRig(t, "", nil)
	cfg := authorizedScope()
	cfg.Paused = true
	cfg.Apps = []settings.App{
		{Exe: "chrome.exe", Name: "谷歌浏览器", Category: "Study", Policy: "Standard", Source: "user", Record: "Chrome"},
		{Exe: "msedge.exe", Name: "Edge", Category: "Work", Policy: "Standard", Source: "user"},
	}
	noon := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r.fill(rulesFor(cfg), using("Chrome", "", noon, time.Minute), using("Chrome", "a.example", noon.Add(time.Minute), 2*time.Minute),
		using("Edge", "a.example", noon.Add(3*time.Minute), 4*time.Minute))
	writeSettings(t, r.dir, true)
	if _, err := (&settings.Store{Path: filepath.Join(r.dir, "settings.json")}).Save(cfg); err != nil {
		t.Fatal(err)
	}
	s := r.run(r.deps())
	r.waitPhase(Paused)
	got, e := s.ReadDays(t.Context(), "2026-12-01", "2026-12-01", 1)
	want := []SumTarget{{Kind: "app", Name: "谷歌浏览器"}, {Kind: "site", Name: "a.example", App: "谷歌浏览器"}, {Kind: "site", Name: "a.example", App: "Edge"}}
	if e != nil || !slices.Equal(got.Targets, want) {
		t.Fatal(got.Targets, e)
	}
	// And so does a single day.
	one, e := s.ReadDay(t.Context(), "2026-12-01", 1)
	if e != nil {
		t.Fatal(e)
	}
	for i, v := range one.Day.Snapshot.Unified.Timeline {
		app := one.Day.Targets[one.Day.Keys.Apps[i]]
		if app.Name != v.App || v.App != "谷歌浏览器" && v.App != "Edge" {
			t.Fatal(v, app)
		}
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}
