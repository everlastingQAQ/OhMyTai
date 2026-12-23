package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
)

// Only native observations are synthetic. These exercises drive the
// supervisor, admission, collector clock, writer, SQLite and V2 read gate.
type replaySource func(context.Context, observe.Sink) error

func (f replaySource) Run(ctx context.Context, k observe.Sink) error { return f(ctx, k) }

type replayStep struct {
	sample observe.Sample
	pid    uint32
	window uintptr
	image  []uint16
	ack    chan struct{}
}
type lab struct {
	*rig
	frames    chan replayStep
	ids       map[uint32]appid.Identity
	inspected atomic.Int32
	started   time.Time
}

func newLab(t *testing.T, dir string, extra ...func(*Deps)) *lab {
	l := &lab{rig: newRig(t, dir, nil), frames: make(chan replayStep), ids: map[uint32]appid.Identity{}, started: at}
	l.rig.start = func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error) {
		return collector.StartSource(ctx, st, replaySource(func(ctx context.Context, k observe.Sink) error {
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case f := <-l.frames:
					g, p := k.Gate(), f.sample
					if !g.Paused && !p.Sleeping && !p.Invalid && !p.Locked && f.pid != 0 {
						owner := collector.Foreground{Executable: "synthetic.exe", Image: f.image}
						owner.PID, owner.Born, owner.HWND = f.pid, uint64(f.pid)*10, f.window
						p.App = cfg.Match(st, owner)
					}
					if !k.Submit(g, p) {
						return ctx.Err()
					}
					close(f.ack)
				}
			}
		}), cfg.Paused)
	}
	d := l.deps()
	d.Inspect = func(p appid.Process) (appid.Identity, appid.Locator) {
		l.inspected.Add(1)
		return l.ids[p.PID], p.Locator
	}
	for _, adjust := range extra {
		adjust(&d)
	}
	l.run(d)
	t.Cleanup(func() {
		l.sup.Stop()
		select {
		case <-l.sup.Finished():
		case <-time.After(5 * time.Second):
			t.Error("leaked supervisor")
		}
	})
	return l
}
func (l *lab) close() {
	l.t.Helper()
	l.sup.Stop()
	if res, ok := l.waitResult(5 * time.Second); !ok || res.Code != 0 || l.lock.rels.Load() != 1 {
		l.t.Fatal("drain", ok, res)
	}
}
func (l *lab) view() settings.Settings {
	l.t.Helper()
	v, e := l.sup.SettingsGet()
	if e != nil || v.Rev != v.Settings.Rev || v.Rev == 0 {
		l.t.Fatal(e, v)
	}
	return v.Settings
}
func (l *lab) grant() {
	l.t.Helper()
	st := l.waitPhase(ConsentNeeded)
	if _, e := l.sup.ConsentGrant(st.StatusRev, settings.ConsentTextVersion); e != nil {
		l.t.Fatal(e)
	}
	l.waitPhase(Recording)
}
func (l *lab) change(p Patch) {
	l.t.Helper()
	s := l.view()
	x, e := l.sup.SettingsUpdate(s.Rev, p)
	if e != nil {
		l.t.Fatal(e)
	}
	if x.Reconfiguring {
		l.waitPhase(Recording, Paused)
	}
}
func (l *lab) policy(op string, id appid.Identity) {
	l.t.Helper()
	l.change(Patch{Change: &AppChange{Action: op, ID: id.ID, Exe: id.Exe}})
}
func (l *lab) pause(to bool) {
	l.t.Helper()
	if p, e := l.sup.SetPaused(to, l.sup.Status().CaptureRev); e != nil || !p.Saved || p.Paused != to {
		l.t.Fatal(e, p)
	}
}
func (l *lab) pushFrame(sec int, pid uint32, custom func(*replayStep)) {
	l.t.Helper()
	tick := uint64(1_000_000 + sec*1000)
	f := replayStep{pid: pid, window: uintptr(pid), sample: observe.Sample{At: l.started.Add(time.Duration(sec) * time.Second), Tick: tick, Input: uint32(tick)}, ack: make(chan struct{})}
	if custom != nil {
		custom(&f)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case l.frames <- f:
	case <-timer.C:
		l.t.Fatal("source stopped", l.sup.Status())
	}
	select {
	case <-f.ack:
	case <-timer.C:
		l.t.Fatal("sample stalled", l.sup.Status())
	}
}

// Prime with one input baseline before the requested first complete second,
// then close the last second with a boundary observation.
func (l *lab) runAt(offset int, ids []uint32) {
	l.t.Helper()
	for i := -1; i <= len(ids); i++ {
		l.pushFrame(offset+i, ids[max(0, min(i, len(ids)-1))], nil)
	}
}
func (l *lab) read(date string) dayview.Day {
	l.t.Helper()
	rr, e := l.sup.ReadDay(context.Background(), date, 1)
	if e != nil || rr.Day.Version != 2 {
		l.t.Fatal(e)
	}
	return rr.Day
}
func repeat(id uint32, n int) []uint32 { return slices.Repeat([]uint32{id}, n) }
func restart(t *testing.T, l *lab) *lab {
	t.Helper()
	l.close()
	next := newLab(t, l.dir)
	next.waitPhase(Recording, Paused)
	return next
}
func sum(d dayview.Day, name string) int64 {
	var seconds int64
	for _, v := range d.Snapshot.AppsRanking {
		if v.Name == name {
			seconds += v.Seconds
		}
	}
	return seconds
}

func TestAutomaticFirstUse600(t *testing.T) {
	l := newLab(t, "")
	l.waitPhase(ConsentNeeded)
	if l.opens.Load() != 0 || l.starts.Load() != 0 || !l.view().CanStart() || l.view().Mode != settings.Automatic {
		t.Fatal("initial privacy gate")
	}
	excluded := appid.Classic("private.exe", "Test", "Private")
	l.policy("exclude", excluded)
	l.close()
	if _, err := os.Stat(filepath.Join(l.dir, "ohmytai.db")); !os.IsNotExist(err) {
		t.Fatal("DB created before consent")
	}
	l = newLab(t, l.dir)
	l.waitPhase(ConsentNeeded)
	if v := l.view(); v.Consent.Granted || !v.Paused || len(v.Apps) != 1 || v.Apps[0].Policy != "Exclude" || l.starts.Load() != 0 {
		t.Fatal(v)
	}
	l.grant()
	ids := map[uint32]appid.Identity{
		1: appid.Classic("Code.exe", "Example", "Editor"), 2: appid.Classic("WeChat.exe", "Example", "Chat"),
		3: appid.Classic("chrome.exe", "Example", "Browser"), 4: appid.Classic("Portable.exe", "", ""),
		5: appid.Package("System_Family!Settings", "SystemSettings.exe"), 6: excluded,
	}
	l.ids = ids
	var order []uint32
	for range 10 {
		order = append(order, repeat(1, 24)...)
		order = append(order, repeat(2, 4)...)
	}
	order = append(order, repeat(3, 180)...)
	order = append(order, repeat(4, 60)...)
	order = append(order, repeat(5, 20)...)
	order = append(order, repeat(6, 60)...)
	if len(order) != 600 {
		t.Fatal("bad oracle")
	}
	l.runAt(0, order)
	if l.starts.Load() != 1 || l.opens.Load() != 1 || l.sup.Status().StoreGen != 1 {
		t.Fatal("discovery restarted source")
	}
	l = restart(t, l)
	v := l.view()
	if len(v.Apps) != 6 || v.Paused || v.Mode != settings.Automatic {
		t.Fatal(v)
	}
	d := l.read("2026-12-01")
	actual := make([]string, len(order))
	var duplicate, missing, wrong, leak, shortLost, anonymous int
	names := []string{"", "Visual Studio Code", "微信", "Google Chrome", "Portable", "系统设置", ""}
	for k, p := range d.Snapshot.Unified.Timeline {
		if d.Targets[d.Keys.Apps[k]].Name != p.App || d.Targets[d.Keys.Unified[k]].Name != p.App {
			t.Fatal("broken V2 key")
		}
		for i := int(p.Start.Sub(at).Seconds()); i < int(p.End.Sub(at).Seconds()); i++ {
			if i < 0 || i >= len(actual) {
				t.Fatal("outside oracle", i)
			}
			if actual[i] != "" {
				duplicate++
			}
			actual[i] = p.App
		}
	}
	for i, id := range order {
		want, got := names[id], actual[i]
		if got == "" {
			anonymous++
		}
		switch {
		case want == "" && got != "":
			leak++
		case want != "" && got == "":
			missing++
		case want != got:
			wrong++
		}
	}
	for n := range 10 {
		if !slices.Contains(actual[n*28+24:n*28+28], "微信") {
			shortLost++
		}
	}
	var reasons [600]activity.Reason
	for _, span := range d.Snapshot.Details {
		start := max(0, int(span.Start.Sub(at).Seconds()))
		end := min(len(reasons), int(span.End.Sub(at).Seconds()))
		for i := start; i < end; i++ {
			reasons[i] = span.Reason
		}
	}
	var oracle strings.Builder
	oracle.WriteString("second,expected,actual,anonymous_exclusion,missing,misattributed,leaked\n")
	var excludedReason int
	for i, id := range order {
		want, got := names[id], actual[i]
		isExcluded := reasons[i] == activity.ReasonExcluded
		if isExcluded {
			excludedReason++
		}
		if isExcluded != (want == "") {
			t.Fatal("wrong anonymous reason", i, reasons[i])
		}
		fmt.Fprintf(&oracle, "%d,%s,%s,%t,%t,%t,%t\n", i, want, got, isExcluded, want != "" && got == "", want != "" && got != "" && want != got, want == "" && got != "")
	}
	if path := os.Getenv("OHMYTAI_ORACLE_OUT"); path != "" {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.WriteString(oracle.String()); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("T11 anonymous_excluded=%d unrecognized=%d", excludedReason, anonymous-excludedReason)
	total := d.Snapshot.Unified.TotalSeconds
	t.Logf("T01 preconsent_sources=0 preconsent_db=0 persisted_exclusion=1 T03/T04 first_portable_second=%t source_starts=1", actual[460] == "Portable")
	t.Logf("T11 seconds=600 total=%d editor=%d chat=%d browser=%d portable=%d settings=%d excluded=%d anonymous=%d missing=%d wrong=%d duplicate=%d lost_short_segments=%d",
		total, sum(d, names[1]), sum(d, names[2]), sum(d, names[3]), sum(d, names[4]), sum(d, names[5]), leak, anonymous, missing, wrong, duplicate, shortLost)
	if total != 540 || sum(d, "微信") != 40 || leak+missing+wrong+duplicate+shortLost != 0 || anonymous != 60 {
		t.Fatal("oracle mismatch")
	}
	l.close()
}

func TestLegacySelectedPauseAndExpansion(t *testing.T) {
	dir := t.TempDir()
	raw := `{"version":1,"rev":7,"consent":{"granted":true,"at":"2026-12-01T00:00:00Z","textVersion":2},"paused":true,"autostart":false,"sites":{"enabled":false},"apps":[{"exe":"A.exe","name":"保留名称","category":"Study","policy":"Standard","source":"user"}],"domains":[]}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	// Pre-upgrade history uses the name registered in M1.
	st, err := activity.Open(filepath.Join(dir, "ohmytai.db"), activity.Rules{Apps: map[string]activity.Rule{"保留名称": {Category: activity.Study}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Record(t.Context(), activity.Event{Start: at.Add(-time.Hour), End: at.Add(-time.Hour + time.Minute), App: "保留名称", State: activity.Active}); err != nil {
		t.Fatal(err)
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	a, b := appid.Classic("A.exe", "Acme", "A"), appid.Classic("B.exe", "Acme", "B")
	l := newLab(t, dir)
	l.waitPhase(Paused)
	l.ids = map[uint32]appid.Identity{1: a, 2: b}
	if s := l.view(); s.Mode != settings.Selected || !s.Paused || len(s.Apps) != 1 || s.Apps[0].Category != "Study" || s.Apps[0].Name != "保留名称" {
		t.Fatal(s)
	}
	l.runAt(0, repeat(2, 60))
	if l.inspected.Load() != 0 {
		t.Fatal("inspected while paused")
	}
	if _, e := l.sup.SettingsUpdate(l.view().Rev, Patch{Scope: &ScopePatch{Mode: settings.Automatic}}); e == nil || e.Code != ipc.CodeInvalid {
		t.Fatal("scope changed without consent", e)
	}
	l.pause(false)
	l.runAt(65, repeat(2, 60))
	l.pause(true)
	l.change(Patch{Change: &AppChange{Action: "edit", Exe: "A.exe", Name: "改名", Category: "Communication"}})
	if v := l.view(); len(v.Apps) != 1 || !v.Paused {
		t.Fatal("learned B in selected mode", v)
	}
	d := l.read("2026-12-01")
	if sum(d, "改名") != 60 || d.Snapshot.Unified.CategorySeconds[activity.Study] != 60 || sum(d, "B") != 0 {
		t.Fatal("history changed or leaked")
	}
	l.change(Patch{Scope: &ScopePatch{Mode: settings.Automatic, Accept: settings.ConsentTextVersion}})
	if v := l.view(); !v.Paused || !v.Consent.Granted || v.Mode != settings.Automatic || l.sup.Status().FirstDate != "2026-12-01" {
		t.Fatal("unexpected resume or lost history", v)
	}
	l.runAt(130, repeat(2, 60))
	l.pause(false)
	l.runAt(195, repeat(2, 60))
	l = restart(t, l)
	d = l.read("2026-12-01")
	if sum(d, "改名") != 60 || sum(d, "B") != 60 || len(l.view().Apps) != 2 {
		t.Fatal(d.Snapshot.AppsRanking, l.view())
	}
	t.Log("T02 legacy_pause=true selected_before=1 B_before=0 B_after_explicit_grant_and_resume=60 original_history=60")
	l.close()
}

func TestExcludeRestoreIdentityPrivacy(t *testing.T) {
	one := appid.Classic("same.exe", "One", "Tool")
	two := appid.Classic("same.exe", "Two", "Tool")
	weak := appid.Classic("same.exe", "", "")
	sibling := appid.Classic("same2.exe", "", "")
	ids := map[uint32]appid.Identity{1: one, 2: two, 3: weak, 4: sibling}
	l := newLab(t, "")
	l.grant()
	l.ids = ids
	l.runAt(0, repeat(1, 60))
	l = restart(t, l)
	if v := l.view(); len(v.Apps) != 1 || v.Apps[0].Category != settings.Uncategorized {
		t.Fatal(v)
	}
	l.change(Patch{Change: &AppChange{Action: "edit", ID: one.ID, Exe: one.Exe, Name: "定制", Category: "Other"}})
	l.policy("exclude", one)
	l = restart(t, l)
	for i, id := range []uint32{1, 3, 2, 4} {
		l.ids = ids
		l.runAt(70+i*70, repeat(id, 60))
		l = restart(t, l)
	}
	v := l.view()
	d := l.read("2026-12-01")
	if len(v.Apps) != 3 || sum(d, "定制") != 60 || sum(d, "same") != 60 || sum(d, "same2") != 60 || d.Snapshot.Unified.TotalSeconds != 180 {
		t.Fatal(v, d.Snapshot.AppsRanking)
	}
	if v.Apps[0].Category != "Other" || v.Apps[0].Policy != "Exclude" {
		t.Fatal("override lost")
	}
	if _, e := l.sup.SettingsUpdate(v.Rev, Patch{Apps: &[]AppPatch{{Exe: "x.exe", Name: "X", Category: "Other"}}}); e == nil {
		t.Fatal("legacy operation erased exclusions")
	}
	l.policy("restore", one)
	l.ids = ids
	l.runAt(360, repeat(1, 60))
	l = restart(t, l)
	if got := sum(l.read("2026-12-01"), "定制"); got != 120 {
		t.Fatal(got)
	}
	l.close()
	for _, file := range []string{"ohmytai.db", "settings.json", "state/last-exit.json"} {
		data, err := os.ReadFile(filepath.Join(l.dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(weak.ID)) {
			t.Fatal("denied weak key was retained")
		}
	}
	t.Log("T08/T13 first=60 excluded=0 ambiguous_denied=60 other_product=60 similar_name=60 restored=60 leakage=0 wrong_merge=0 explicit_other_preserved=true")
}

func TestHiddenAndUnresolvableNeverLearn(t *testing.T) {
	l := newLab(t, "")
	l.grant()
	marker := "synthetic-private"
	l.ids = map[uint32]appid.Identity{
		1: appid.Classic("screen.exe", "", ""), 2: appid.Classic("javaw.exe", "Host", "Shared"),
		3: {}, 4: appid.Classic("C:\\"+marker+"\\test.exe", "", ""), 5: appid.Package("https://"+marker+".invalid/", "test.exe"),
	}
	for i := -1; i <= 300; i++ {
		pid := uint32(max(1, 1+i/60))
		l.pushFrame(i, pid, func(f *replayStep) {
			f.sample.Locked = i < 60
			f.sample.Sleeping = i >= 60 && i < 120
			if i >= 120 && i < 180 {
				f.pid = 2
			}
			if i >= 180 && i < 210 {
				f.pid = 0
			}
			if i >= 210 && i < 220 {
				f.pid = 3
			}
			if i >= 220 && i < 230 {
				f.sample.Invalid = true
			}
			if i >= 230 && i < 250 {
				f.pid = 4
			}
			if i >= 250 {
				f.pid = 5
			}
		})
	}
	l.pause(true)
	inspected := l.inspected.Load()
	l.runAt(305, repeat(1, 60))
	if l.inspected.Load() != inspected {
		t.Fatal("pause read identity")
	}
	l = restart(t, l)
	d := l.read("2026-12-01")
	if d.Snapshot.Unified.TotalSeconds != 0 || len(l.view().Apps) != 0 {
		t.Fatal("stop leak", l.view())
	}
	data, _ := json.Marshal(d)
	l.close()
	for _, p := range []string{"ohmytai.db", "settings.json", "state/last-exit.json"} {
		b, e := os.ReadFile(filepath.Join(l.dir, p))
		if e != nil {
			t.Fatal(e)
		}
		data = append(data, b...)
	}
	for _, word := range []string{marker, "screen.exe", "javaw.exe", "test.exe", "https://"} {
		if strings.Contains(string(data), word) {
			t.Fatal("leak in persisted files or V2")
		}
	}
	t.Log("T05/T12/T14/T15 shared_host_unverified=60 lock=60 sleep=60 invalid_or_unknown=120 pause=60 credited=0 discovered=0")
}

func TestProcessAndStoreGrouping(t *testing.T) {
	pkg1 := appid.Package("Family!Editor", "modern.exe")
	pkg2 := appid.Package("Family!Reader", "modern.exe")
	browser := appid.Classic("chrome.exe", "Test", "Browser")
	editor := appid.Classic("Editor.exe", "Test", "Editor")
	launcher := appid.Classic("launcher.exe", "Game", "Suite")
	game := appid.Classic("game.exe", "Game", "Suite")
	l := newLab(t, "")
	l.grant()
	l.ids = map[uint32]appid.Identity{1: pkg1, 2: pkg2, 3: browser, 4: browser, 5: editor, 6: launcher, 7: game, 8: appid.Classic("updater.exe", "", "")}
	for i := -1; i <= 360; i++ {
		id := uint32(7)
		switch {
		case i < 60:
			id = 1
		case i < 120:
			id = 2
		case i < 150:
			id = 3
		case i < 180:
			id = 4
		case i < 240:
			id = 5
		case i < 260:
			id = 6
		}
		l.pushFrame(i, id, func(f *replayStep) {
			if id == 5 && i >= 210 {
				f.window = 101
			}
		})
	}
	if l.opens.Load() != 1 || l.starts.Load() != 1 {
		t.Fatal("discovery restarted capture")
	}
	l = restart(t, l)
	d := l.read("2026-12-01")
	v := l.view()
	if len(v.Apps) != 6 || d.Snapshot.Unified.TotalSeconds != 360 || sum(d, "Google Chrome") != 60 || sum(d, "Editor") != 60 || sum(d, "launcher") != 20 || sum(d, "game") != 100 {
		t.Fatal(v, d.Snapshot.AppsRanking)
	}
	for _, a := range v.Apps {
		if a.ID == pkg1.ID || a.ID == pkg2.ID {
			if sum(d, a.Name) != 60 {
				t.Fatal("store app merged")
			}
		}
		if a.Exe == "updater.exe" {
			t.Fatal("unused application")
		}
	}
	// Moving a package and changing its executable keeps the same app ID.
	l.policy("exclude", pkg1)
	l.ids = map[uint32]appid.Identity{1: appid.Package("Family!Editor", "new.exe")}
	l.runAt(370, repeat(1, 60))
	l = restart(t, l)
	if d = l.read("2026-12-01"); d.Snapshot.Unified.TotalSeconds != 360 || len(l.view().Apps) != 6 {
		t.Fatal("package update bypassed exclusion")
	}
	t.Log("T04/T05/T06/T07/T09/T10 packages=60+60 editor_windows=60 browser_processes=60 launcher=20 game=100 background_updater=0 post_move_leak=0")
	l.close()
}

func TestDiscoveryIdleAcrossMidnight(t *testing.T) {
	for _, idle := range []int{299, 300} {
		t.Run(fmt.Sprint(idle), func(t *testing.T) {
			l := newLab(t, "")
			l.grant()
			l.started = time.Date(2026, 12, 1, 23, 57, 30, 0, time.UTC)
			l.ids[1] = appid.Classic("Editor.exe", "", "")
			for i := -1; i <= idle+1; i++ {
				l.pushFrame(i, 1, func(f *replayStep) {
					if i > 0 && i <= idle {
						f.sample.Input = 1_000_000
					}
				})
			}
			l = restart(t, l)
			first := l.read("2026-12-01").Snapshot.Unified.TotalSeconds
			second := l.read("2026-12-02").Snapshot.Unified.TotalSeconds
			wantFirst, wantSecond := int64(150), int64(150)
			if idle == 300 {
				wantFirst, wantSecond = 1, 0
			}
			if first != wantFirst || second != wantSecond {
				t.Fatal(first, second)
			}
			t.Logf("T14 idle=%d first_day=%d second_day=%d", idle, first, second)
			l.close()
		})
	}
}

func TestAutomaticSkipsTransientSystemShells(t *testing.T) {
	l := newLab(t, "")
	l.grant()
	l.ids = map[uint32]appid.Identity{
		1:  appid.Package("Microsoft.Windows.Search!App", "SearchHost.exe"),
		2:  appid.Package("Microsoft.Windows.ShellExperienceHost!App", "ShellExperienceHost.exe"),
		3:  appid.Classic("ShellHost.exe", "Microsoft", "Shell"),
		4:  appid.Package("Microsoft.Windows.StartMenuExperienceHost!App", "StartMenuExperienceHost.exe"),
		5:  appid.Classic("OpenWith.exe", "Microsoft", "OpenWith"),
		6:  appid.Classic("PickerHost.exe", "Microsoft", "Picker"),
		7:  appid.Package("Microsoft.LockApp!WindowsDefaultLockScreen", "LockApp.exe"),
		8:  appid.Classic("explorer.exe", "Microsoft", "Windows"),
		9:  appid.Package("Windows.ImmersiveControlPanel!App", "SystemSettings.exe"),
		10: appid.Classic("Taskmgr.exe", "Microsoft", "Task Manager"),
	}
	var order []uint32
	for _, pid := range []uint32{8, 9, 10, 1, 2, 3, 4, 5, 6, 7} {
		order = append(order, repeat(pid, 15)...)
	}
	l.runAt(0, order)
	l = restart(t, l)
	v := l.view()
	d := l.read("2026-12-01")
	if len(v.Apps) != 3 {
		t.Fatalf("discovered %d apps, want only explorer/SystemSettings/Taskmgr: %+v", len(v.Apps), v.Apps)
	}
	for _, a := range v.Apps {
		if appid.SystemShell(a.Exe) {
			t.Fatalf("transient system shell was discovered: %+v", a)
		}
	}
	if d.Snapshot.Unified.TotalSeconds != 45 || sum(d, "文件资源管理器") != 15 || sum(d, "系统设置") != 15 || sum(d, "Taskmgr") != 15 {
		t.Fatalf("unexpected totals: total=%d ranking=%+v", d.Snapshot.Unified.TotalSeconds, d.Snapshot.AppsRanking)
	}

	// An existing/explicitly configured rule for a transient shell still works.
	explicit := appid.Package("Microsoft.Windows.Search!App", "SearchHost.exe")
	l.policy("exclude", explicit)
	l.policy("restore", explicit)
	l.change(Patch{Change: &AppChange{Action: "edit", ID: explicit.ID, Exe: explicit.Exe, Name: "Windows Search", Category: "Other"}})
	l.ids = map[uint32]appid.Identity{1: explicit}
	l.runAt(200, repeat(1, 20))
	l = restart(t, l)
	d = l.read("2026-12-01")
	if got := sum(d, "Windows Search"); got != 20 {
		t.Fatalf("explicitly configured shell app seconds = %d, want 20", got)
	}
	l.close()

	// Legacy weak basename rule (ID=="" via byExe) and explicit Exclude rules on
	// transient shells must both bypass the automatic-discovery skip.
	openWithID := appid.Classic("OpenWith.exe", "Microsoft", "OpenWith")
	shellHostID := appid.Classic("ShellHost.exe", "Microsoft", "Shell")
	pickerID := appid.Classic("PickerHost.exe", "Microsoft", "Picker")
	regSettings := settings.Settings{
		Mode:    settings.Automatic,
		Version: settings.Version,
		Consent: settings.Consent{Granted: true, TextVersion: settings.ConsentTextVersion},
		Apps: []settings.App{
			{ID: "", Exe: "OpenWith.exe", Name: "Legacy OpenWith", Category: "Other", Policy: "Standard", Source: "user"},
			{ID: shellHostID.ID, Exe: shellHostID.Exe, Name: "Shell Host", Category: "Other", Policy: "Exclude", Source: "user"},
			{ID: "", Exe: "PickerHost.exe", Name: "Picker Host", Category: "Other", Policy: "Exclude", Source: "user"},
		},
	}
	byPID := map[uint32]appid.Identity{1: openWithID, 2: shellHostID, 3: pickerID}
	reg := newRegistry(regSettings, func(p appid.Process) (appid.Identity, appid.Locator) {
		return byPID[p.PID], p.Locator
	}, nil)
	fgFor := func(pid uint32, born uint64, exe string) collector.Foreground {
		fg := collector.Foreground{Executable: exe}
		fg.PID, fg.Born = pid, born
		return fg
	}
	if name, rule := reg.resolve(fgFor(1, 10, "OpenWith.exe")); name != "Legacy OpenWith" || rule.Policy != activity.Standard {
		t.Fatalf("legacy weak basename rule on transient shell = (%q, %+v), want (Legacy OpenWith, Standard)", name, rule)
	}
	if name, rule := reg.resolve(fgFor(2, 20, "ShellHost.exe")); name != "OMT-Excluded" || rule.Policy != activity.Exclude {
		t.Fatalf("explicit byID Exclude rule on transient shell = (%q, %+v), want (OMT-Excluded, Exclude)", name, rule)
	}
	if name, rule := reg.resolve(fgFor(3, 30, "PickerHost.exe")); name != "OMT-Excluded" || rule.Policy != activity.Exclude {
		t.Fatalf("legacy weak Exclude rule on transient shell = (%q, %+v), want (OMT-Excluded, Exclude)", name, rule)
	}
}
