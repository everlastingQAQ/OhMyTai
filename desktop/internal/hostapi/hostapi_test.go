package hostapi

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/zone"
)

type feed struct{ in chan observe.Sample }

func (f *feed) Run(ctx context.Context, sink observe.Sink) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case p := <-f.in:
			if !sink.Submit(sink.Gate(), p) {
				return ctx.Err()
			}
		}
	}
}

type env struct {
	t    *testing.T
	dir  string
	sup  *supervisor.Supervisor
	api  *API
	ui   *ipc.MemListener
	ctl  *ipc.MemListener
	feed *feed
	res  chan supervisor.Result
}

type fakeUI struct {
	left  []uint64
	mu    sync.Mutex
	shows int
	ready []uint32
}

func (f *fakeUI) Show() string            { f.mu.Lock(); f.shows++; f.mu.Unlock(); return "started" }
func (f *fakeUI) Ready(pid uint32)        { f.mu.Lock(); f.ready = append(f.ready, pid); f.mu.Unlock() }
func (f *fakeUI) WebView2(uint32, string) {}
func (f *fakeUI) Connected(uint32) bool   { return true }
func (f *fakeUI) Disconnected(uint32)     {}
func (f *fakeUI) Attached(uint32)         {}
func (f *fakeUI) Leaving(_ uint32, ask uint64) {
	f.mu.Lock()
	f.left = append(f.left, ask)
	f.mu.Unlock()
}

func start(t *testing.T, consented bool, loc *time.Location) *env {
	t.Helper()
	return startWith(t, t.TempDir(), consented, loc, nil)
}

// startWith is start on a given data directory; change may add to the
// supervisor's dependencies.
func startWith(t *testing.T, dir string, consented bool, loc *time.Location, change func(*supervisor.Deps)) *env {
	t.Helper()
	if consented {
		s := settings.Default()
		s.Consent = settings.Consent{Granted: true, At: "2026-12-01T00:00:00Z", TextVersion: settings.ConsentTextVersion}
		s.Paused = false
		s.Apps = []settings.App{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
		// A synthetic, clean prior run. Missing exit evidence forces pause.
		if err := (settings.State{Dir: filepath.Join(dir, "state")}).WriteLastExit(settings.LastExit{Reason: "ok", At: s.Consent.At}); err != nil {
			t.Fatal(err)
		}
		if _, err := (&settings.Store{Path: filepath.Join(dir, "settings.json")}).Save(s); err != nil {
			t.Fatal(err)
		}
	}
	e := &env{t: t, dir: dir, feed: &feed{in: make(chan observe.Sample, 4096)}, ui: ipc.NewMemListener(), ctl: ipc.NewMemListener(), res: make(chan supervisor.Result, 1)}
	z := zone.Fixed(loc)
	var api *API
	held := false
	var mu sync.Mutex
	d := supervisor.Deps{
		DBPath:    filepath.Join(dir, "ohmytai.db"),
		EnsureDir: func() error { return nil },
		Lock: func() (func() error, error) {
			mu.Lock()
			defer mu.Unlock()
			if held {
				return nil, supervisor.ErrLocked
			}
			held = true
			return func() error { mu.Lock(); held = false; mu.Unlock(); return nil }, nil
		},
		Settings: &settings.Store{Path: filepath.Join(dir, "settings.json")},
		State:    settings.State{Dir: filepath.Join(dir, "state")},
		Open:     activity.Open,
		Start: func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error) {
			return collector.StartSource(ctx, st, e.feed, cfg.Paused)
		},
		Zone:      z,
		Autostart: func(bool) error { return nil },
		OnStatus:  func(s supervisor.Status) { api.OnStatus(s) },
		OnChange:  func(c collector.Change, g uint64) { api.OnChange(c, g) },
		T: supervisor.Timings{StandbyRetry: 50 * time.Millisecond, SettingsRetry: 50 * time.Millisecond, ReadBudget: time.Second,
			ReadStall: 2 * time.Second, StopReadWait: 300 * time.Millisecond, WaitStep: 100 * time.Millisecond,
			SourceBackoff: []time.Duration{20 * time.Millisecond, 20 * time.Millisecond, 20 * time.Millisecond}, SourceWindow: time.Minute},
	}
	if change != nil {
		change(&d)
	}
	e.sup = supervisor.New(d)
	api = New(e.sup, z, &fakeUI{})
	e.api = api
	uiSrv := &ipc.Server{Kind: ipc.PipeUI, Build: "b", Epoch: "ep", Caps: Caps, Limits: ipc.UILimits(), Handler: api, Admit: api.Admit, Attach: api.Attach, Detach: api.Detach}
	ctlSrv := &ipc.Server{Kind: ipc.PipeCtl, Build: "b", Epoch: "ep", Limits: ipc.CtlLimits(), Handler: api}
	go uiSrv.Serve(e.ui)
	go ctlSrv.Serve(e.ctl)
	go func() { e.res <- e.sup.Run() }()
	t.Cleanup(func() {
		e.sup.Stop()
		select {
		case <-e.res:
		case <-time.After(5 * time.Second):
		}
		e.ui.Close()
		e.ctl.Close()
	})
	return e
}

type client struct {
	*ipc.Client
	mu  sync.Mutex
	evs []ipc.Event
}

func (e *env) dial(role string) *client {
	e.t.Helper()
	l := e.ui
	if role == ipc.RoleActivate {
		l = e.ctl
	}
	conn, err := l.Dial()
	if err != nil {
		e.t.Fatal(err)
	}
	c := &client{}
	cl, err := ipc.Dial(conn, role, "b", 16<<20, func(ev ipc.Event) { c.mu.Lock(); c.evs = append(c.evs, ev); c.mu.Unlock() })
	if err != nil {
		e.t.Fatal(err)
	}
	c.Client = cl
	e.t.Cleanup(cl.Close)
	return c
}

func (c *client) call(t *testing.T, m string, p any) (json.RawMessage, *ipc.Error) {
	t.Helper()
	return c.Call(context.Background(), m, p)
}

func (e *env) waitPhase(p string) supervisor.Status {
	e.t.Helper()
	for i := 0; i < 1000; i++ {
		if st := e.sup.Status(); st.Phase == p {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.t.Fatalf("phase %s not reached: %+v", p, e.sup.Status())
	return supervisor.Status{}
}

// T-I11: every method in every reachable phase answers as the table says;
// roles give forbidden, phases give unavailable{phase}.
func TestPermissionTable(t *testing.T) {
	want := map[string][2]string{ // method -> roles, phases (joined)
		"status.get":         {"ui,activate", "all"},
		"zone.get":           {"ui", "all"},
		"ui.show":            {"activate", "all"},
		"ui.ready":           {"ui", "all"},
		"ui.status":          {"ui", "all"},
		"consent.grant":      {"ui", "consent_needed"},
		"settings.get":       {"ui", "all but starting,standby"},
		"apps.describe":      {"ui", "recording,paused"},
		"settings.update":    {"ui", "consent_needed,recording,paused,config_error"},
		"day.read":           {"ui", "recording,paused,source_retry,source_error"},
		"days.read":          {"ui", "recording,paused,source_retry,source_error"},
		"names.read":         {"ui", "recording,paused,source_retry,source_error"},
		"names.update":       {"ui", "recording,paused"},
		"suggestions.read":   {"ui", "recording,paused,source_retry,source_error"},
		"corrections.read":   {"ui", "recording,paused,source_retry,source_error"},
		"corrections.update": {"ui", "recording,paused"},
		"websites.get":       {"ui", "consent_needed,opening,recording,paused,reconfiguring,source_retry,source_error,storage_error,recovery_needed,config_error"},
		"websites.icons":     {"ui", "consent_needed,opening,recording,paused,reconfiguring,source_retry,source_error,storage_error,recovery_needed,config_error"},
		"websites.update":    {"ui", "consent_needed,recording,paused,source_retry,source_error"},
		"language.set":       {"ui", "consent_needed,recording,paused,source_retry,source_error,config_error"},
		"capture.setPaused":  {"ui", "recording,paused"},
		"ui.leaving":         {"ui", "all"},
		"notice.dismiss":     {"ui", "all but starting,standby,stopping"},
		"phase.retry":        {"ui", "source_error,storage_error,recovery_needed,config_error"},
		"data.status":        {"ui", "all"},
		"data.backup":        {"ui", "recording,paused,source_retry,source_error"},
		"data.export":        {"ui", "recording,paused,source_retry,source_error"},
		"data.inspect":       {"ui", "consent_needed,recovery_needed,storage_error,recording,paused,source_retry,source_error"},
		"data.restore":       {"ui", "consent_needed,recovery_needed,storage_error,recording,paused,source_retry,source_error"},
		"data.discard":       {"ui", "all"},
	}
	if len(want) != len(Table) {
		t.Fatal("table size")
	}
	for m, w := range want {
		r := Table[m]
		if strings.Join(r.roles, ",") != w[0] {
			t.Errorf("%s roles %v", m, r.roles)
		}
		ph := strings.Join(r.phases, ",")
		switch w[1] {
		case "all":
			if len(r.phases) != len(All) {
				t.Errorf("%s phases %v", m, ph)
			}
		case "all but starting,standby":
			if len(r.phases) != len(All)-2 || slices.Contains(r.phases, "starting") || slices.Contains(r.phases, "standby") {
				t.Errorf("%s phases %v", m, ph)
			}
		case "all but starting,standby,stopping":
			if len(r.phases) != len(All)-3 || slices.Contains(r.phases, "starting") || slices.Contains(r.phases, "standby") || slices.Contains(r.phases, "stopping") {
				t.Errorf("%s phases %v", m, ph)
			}
		default:
			if ph != w[1] {
				t.Errorf("%s phases %v", m, ph)
			}
		}
	}
	// live: consent_needed and recording
	for _, consented := range []bool{false, true} {
		e := start(t, consented, time.UTC)
		phase := supervisor.ConsentNeeded
		if consented {
			phase = supervisor.Recording
		}
		e.waitPhase(phase)
		ui := e.dial(ipc.RoleUI)
		for m, r := range Table {
			_, err := ui.call(t, m, map[string]any{})
			allowedRole := slices.Contains(r.roles, ipc.RoleUI)
			allowedPhase := slices.Contains(r.phases, phase)
			switch {
			case !allowedRole:
				if err == nil || err.Code != ipc.CodeForbidden {
					t.Errorf("%s %s: %v", phase, m, err)
				}
			case !allowedPhase:
				if err == nil || err.Code != ipc.CodeUnavailable || err.Extra["phase"] != phase {
					t.Errorf("%s %s: %v", phase, m, err)
				}
			default:
				// This system has no link to an extension; websites_test.go has one.
				if err != nil && err.Code != ipc.CodeBadRequest && !(strings.HasPrefix(m, "websites.") && err.Code == ipc.CodeIncompatible) {
					t.Errorf("%s %s with empty params: %v", phase, m, err)
				}
			}
		}
		act := e.dial(ipc.RoleActivate)
		if _, err := act.call(t, "day.read", map[string]any{"date": "2026-12-01", "zoneRev": 1}); err == nil || err.Code != ipc.CodeForbidden {
			t.Error("activate read a day", err)
		}
		if _, err := act.call(t, "days.read", map[string]any{"from": "2026-12-01", "to": "2026-12-02", "zoneRev": 1}); err == nil || err.Code != ipc.CodeForbidden {
			t.Error("activate read many days", err)
		}
	}
}

// T-I9: no error carries anything but code, retry and the named extras.
func TestErrorsDoNotLeak(t *testing.T) {
	e := start(t, true, time.UTC)
	e.waitPhase(supervisor.Recording)
	ui := e.dial(ipc.RoleUI)
	probes := []struct {
		m string
		p any
	}{
		{"day.read", map[string]any{"date": `C:\Users\x\secret.db`, "zoneRev": 1}},
		{"day.read", map[string]any{"date": "2026-12-01", "zoneRev": 99}},
		{"day.read", "not an object"},
		{"days.read", map[string]any{"from": `C:\Users\x\secret.db`, "to": "2026-12-01", "zoneRev": 1}},
		{"days.read", map[string]any{"from": "2026-12-01", "to": "2026-12-02", "zoneRev": 99}},
		{"days.read", map[string]any{"from": "2026-12-01", "to": "2026-12-02", "zoneRev": 1, "app": "private"}},
		{"settings.update", map[string]any{"rev": 0, "patch": map[string]any{"apps": []map[string]string{{"exe": `D:\private\path\x.exe`, "name": "X"}}}}},
		{"settings.update", map[string]any{"rev": 999, "patch": map[string]any{}}},
		{"capture.setPaused", map[string]any{"paused": true, "baseRev": 999}},
		{"phase.retry", map[string]any{"statusRev": 1}},
		{"nosuch", map[string]any{"x": "/etc/passwd"}},
	}
	for _, p := range probes {
		_, err := ui.call(t, p.m, p.p)
		if err == nil {
			continue
		}
		b, _ := json.Marshal(err)
		var m map[string]any
		json.Unmarshal(b, &m)
		for k := range m {
			if !slices.Contains([]string{"code", "retry", "phase", "captureRev", "paused", "statusRev", "rev"}, k) {
				t.Errorf("%s: field %q in %s", p.m, k, b)
			}
		}
		if strings.ContainsAny(string(b), `\/`) || strings.Contains(string(b), "secret") || strings.Contains(string(b), "private") {
			t.Errorf("%s leaks: %s", p.m, b)
		}
	}
}

// dayview.ReadDay on an empty store for America/Havana 2025-03-09 encodes the
// canonical V2 empty-day JSON wire format.
func TestProtocolExampleHavana(t *testing.T) {
	const example = `{"Version":2,"Snapshot":{"Unified":{"Date":"2025-03-09","TotalSeconds":0,"HourlySeconds":[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0],"CategorySeconds":{},"Timeline":[],"Ranking":[]},"AppsRanking":[],"Details":[{"Start":"2025-03-09T01:00:00-04:00","End":"2025-03-10T00:00:00-04:00","Reason":11}]},"Targets":[],"Keys":{"Unified":[],"Apps":[]},"Zone":[{"Start":1741496400,"End":1741579200,"Offset":-14400}]}`
	loc, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Fatal(err)
	}
	st, err := activity.Open(":memory:", activity.Rules{Apps: map[string]activity.Rule{}})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d, err := dayview.ReadDay(context.Background(), st, "2025-03-09", loc)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(d)
	if string(got) != example {
		t.Fatalf("got\n%s\nwant\n%s", got, example)
	}
	// and the frontend fixture, when the sibling tree is present
	fx := filepath.Join("..", "..", "..", "frontend", "test", "fixtures", "v2", "zones", "empty-America-Havana-2025-03-09.json")
	if b, err := os.ReadFile(fx); err == nil {
		var buf bytes.Buffer
		if err := json.Compact(&buf, b); err != nil {
			t.Fatal(err)
		}
		if buf.String() != example {
			t.Fatalf("frontend fixture differs:\n%s", buf.String())
		}
	} else {
		t.Logf("frontend fixture not found (%v); compared with the 02-ipc example only", err)
	}
}

func idleSample(at time.Time, i int) observe.Sample {
	tick := uint64(100000 + i*1000)
	p := observe.Sample{At: at.Add(time.Duration(i) * time.Second), Tick: tick, Input: uint32(tick), App: "Editor"}
	if i > 0 {
		p.Input = 100000
	}
	return p
}

type dayEvent struct {
	DataRev uint64   `json:"dataRev"`
	Dates   []string `json:"dates"`
}

func (c *client) dayEvents() []dayEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []dayEvent
	for _, e := range c.evs {
		if e.N == "day.changed" {
			var p dayEvent
			json.Unmarshal(e.P, &p)
			out = append(out, p)
		}
	}
	return out
}

func readTotal(t *testing.T, c *client, date string, zoneRev uint64) (int64, uint64) {
	t.Helper()
	for i := 0; i < 20; i++ {
		r, err := c.call(t, "day.read", map[string]any{"date": date, "zoneRev": zoneRev})
		if err != nil && err.Code == ipc.CodeBusy {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var rr struct {
			DataRev uint64      `json:"dataRev"`
			Day     dayview.Day `json:"day"`
		}
		if err := json.Unmarshal(r, &rr); err != nil {
			t.Fatal(err)
		}
		return rr.Day.Snapshot.Unified.TotalSeconds, rr.DataRev
	}
	t.Fatal("busy")
	return 0, 0
}

// T-C2: the n=300 midnight idle sequence through the real pipeline: the last
// commit yields one day.changed with both dates; rereading gives 1 and 0
// (n=299: 181 and 119).
func TestMidnightIdleRefresh(t *testing.T) {
	for _, n := range []int{299, 300} {
		e := start(t, true, time.UTC)
		e.waitPhase(supervisor.Recording)
		ui := e.dial(ipc.RoleUI)
		at := time.Date(2026, 12, 1, 23, 56, 59, 0, time.UTC)
		for i := -1; i <= n; i++ {
			e.feed.in <- idleSample(at, i)
		}
		// Wait until every pre-trigger sample has been submitted and all full
		// 15 s batches before the tail [00:01:45, 00:02:00) have committed
		// (182 s on 2026-12-01 + 105 s on 2026-12-02 = 287 committed, with
		// the remaining (n+1)-287 closed seconds buffered in the tail batch).
		const preCommitted = 182 + 105
		wantPending := n + 1 - preCommitted
		settleDeadline := time.Now().Add(5 * time.Second)
		for {
			st := e.sup.Status()
			if len(e.feed.in) == 0 && st.Write.Committed == preCommitted && st.Write.Pending == wantPending {
				break
			}
			if time.Now().After(settleDeadline) {
				t.Fatalf("n=%d: pre-trigger writes did not settle: feed=%d write=%+v", n, len(e.feed.in), st.Write)
			}
			time.Sleep(5 * time.Millisecond)
		}
		_, preRev := readTotal(t, ui, "2026-12-02", 1)
		if n == 299 {
			// The tail batch commits after 15 s; pause (a stop that keeps
			// the 299 s of short idle) and let paused seconds fill it.
			st := e.sup.Status()
			if _, err := ui.call(t, "capture.setPaused", map[string]any{"paused": true, "baseRev": st.CaptureRev}); err != nil {
				t.Fatal(err)
			}
			for i := n + 1; i <= n+40; i++ {
				e.feed.in <- idleSample(at, i)
			}
		} else {
			// The sample at 00:02:00 closes the 300th idle second, which
			// completes the batch [00:01:45, 00:02:00) (340 §8.2).
			e.feed.in <- idleSample(at, n+1)
		}
		deadline := time.Now().Add(5 * time.Second)
		var both bool
		for time.Now().Before(deadline) && !both {
			for _, ev := range ui.dayEvents() {
				if ev.DataRev > preRev && slices.Contains(ev.Dates, "2026-12-01") && slices.Contains(ev.Dates, "2026-12-02") {
					both = true
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !both {
			t.Fatalf("n=%d: no new day.changed with both dates: %v", n, ui.dayEvents())
		}
		y, _ := readTotal(t, ui, "2026-12-01", 1)
		d, _ := readTotal(t, ui, "2026-12-02", 1)
		want := [2]int64{181, 119}
		if n == 300 {
			want = [2]int64{1, 0}
		}
		if y != want[0] || d != want[1] {
			t.Fatalf("n=%d: yesterday %d today %d, want %v", n, y, d, want)
		}
	}
}

// W10 / T-I8 over the pipe; T-F7 is the page side.
func TestLateResumeConflictOverPipe(t *testing.T) {
	e := start(t, true, time.UTC)
	st := e.waitPhase(supervisor.Recording)
	ui := e.dial(ipc.RoleUI)
	r, err := ui.call(t, "capture.setPaused", map[string]any{"paused": true, "baseRev": st.CaptureRev})
	if err != nil {
		t.Fatal(err)
	}
	_ = r
	_, err = ui.call(t, "capture.setPaused", map[string]any{"paused": false, "baseRev": st.CaptureRev})
	if err == nil || err.Code != ipc.CodeConflict || err.Extra["paused"] != true {
		t.Fatal(err)
	}
	// status.changed reached the client
	time.Sleep(100 * time.Millisecond)
	ui.mu.Lock()
	var seen bool
	for _, ev := range ui.evs {
		if ev.N == "status.changed" && strings.Contains(string(ev.P), `"paused":true`) {
			seen = true
		}
	}
	ui.mu.Unlock()
	if !seen {
		t.Fatal("no status.changed")
	}
}

// Consent over the pipe, as the page does it (02-ipc §5.3 sequence).
func TestConsentSequenceOverPipe(t *testing.T) {
	e := start(t, false, time.UTC)
	e.waitPhase(supervisor.ConsentNeeded)
	ui := e.dial(ipc.RoleUI)
	raw, _ := ui.call(t, "status.get", nil)
	var st supervisor.Status
	json.Unmarshal(raw, &st)
	if _, err := ui.call(t, "capture.setPaused", map[string]any{"paused": false, "baseRev": 0}); err == nil || err.Code != ipc.CodeUnavailable || err.Extra["phase"] != "consent_needed" {
		t.Fatal(err)
	}
	initial, _ := e.sup.SettingsGet()
	if _, err := ui.call(t, "settings.update", map[string]any{"rev": initial.Rev, "patch": map[string]any{"scope": map[string]string{"mode": settings.Selected}}}); err != nil {
		t.Fatal(err)
	}
	st = e.sup.Status()
	if _, err := ui.call(t, "consent.grant", map[string]any{"statusRev": st.StatusRev, "textVersion": settings.ConsentTextVersion}); err == nil || err.Code != ipc.CodeNoApps {
		t.Fatal(err)
	}
	raw, _ = ui.call(t, "settings.get", nil)
	var sv supervisor.SettingsView
	json.Unmarshal(raw, &sv)
	if _, err := ui.call(t, "settings.update", map[string]any{"rev": sv.Rev, "patch": map[string]any{"apps": []map[string]string{{"exe": "editor.exe", "name": "Editor", "category": "Work"}}}}); err != nil {
		t.Fatal(err)
	}
	raw, _ = ui.call(t, "status.get", nil)
	json.Unmarshal(raw, &st)
	if _, err := ui.call(t, "consent.grant", map[string]any{"statusRev": st.StatusRev, "textVersion": settings.ConsentTextVersion}); err != nil {
		t.Fatal(err)
	}
	e.waitPhase(supervisor.Recording)
	// activation while stopping answers stopping
	act := e.dial(ipc.RoleActivate)
	r, err := act.call(t, "ui.show", nil)
	if err != nil || !strings.Contains(string(r), "started") {
		t.Fatal(string(r), err)
	}
	// bad dates
	if _, err := ui.call(t, "day.read", map[string]any{"date": "2026-02-30", "zoneRev": 1}); err == nil || err.Code != ipc.CodeBadDate {
		t.Fatal(err)
	}
	if _, err := ui.call(t, "day.read", map[string]any{"date": "2026-12-01", "zoneRev": 2}); err == nil || err.Code != ipc.CodeZoneStale {
		t.Fatal(err)
	}
	e.sup.Stop()
	time.Sleep(50 * time.Millisecond)
	ui.mu.Lock()
	var exiting bool
	for _, ev := range ui.evs {
		if ev.N == "app.exiting" {
			exiting = true
		}
	}
	ui.mu.Unlock()
	if !exiting {
		t.Fatal("no app.exiting")
	}
}

func TestExitGraceIsBoundedEvenWithAnUnresponsiveWindow(t *testing.T) {
	e := start(t, false, time.UTC)
	c := e.dial(ipc.RoleUI)
	if _, err := c.call(t, "status.get", nil); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	e.api.WaitForUIExit(30 * time.Millisecond)
	elapsed := time.Since(started)
	if elapsed < 30*time.Millisecond || elapsed > 500*time.Millisecond {
		t.Fatalf("unresponsive peer grace period %v", elapsed)
	}
	c.mu.Lock()
	delivered := slices.ContainsFunc(c.evs, func(ev ipc.Event) bool { return ev.N == "app.exiting" })
	c.mu.Unlock()
	if !delivered {
		t.Fatal("no exit event")
	}
	go c.Close()
	started = time.Now()
	e.api.WaitForUIExit(2 * time.Second)
	if time.Since(started) > time.Second {
		t.Fatal("did not release on peer EOF")
	}
}

func TestDismissNoticeRolePhasesAndParams(t *testing.T) {
	e := start(t, false, time.UTC)
	e.waitPhase(supervisor.ConsentNeeded)
	act := e.dial(ipc.RoleActivate)
	if _, err := act.call(t, "notice.dismiss", map[string]any{"kind": "last"}); err == nil || err.Code != ipc.CodeForbidden {
		t.Fatalf("activate role: %v", err)
	}
	ui := e.dial(ipc.RoleUI)
	for _, bad := range []any{
		map[string]any{},
		map[string]any{"kind": "conn"},
		map[string]any{"kind": "last", "lost": 1},
		map[string]any{"kind": "reset", "unconfirmed": 0},
		map[string]any{"kind": "settled", "lost": 0},
		map[string]any{"kind": "last", "extra": true},
		map[string]any{"kind": "write"},
		map[string]any{"kind": "write", "lost": 1},
		map[string]any{"kind": "write", "lost": 0, "unconfirmed": 0},
		map[string]any{"kind": "write", "lost": -1, "unconfirmed": 0},
		map[string]any{"kind": "write", "lost": 1, "unconfirmed": 0, "extra": 1},
	} {
		if _, err := ui.call(t, "notice.dismiss", bad); err == nil || err.Code != ipc.CodeBadRequest {
			t.Errorf("bad params %v: %v", bad, err)
		}
	}
	if _, err := ui.call(t, "notice.dismiss", map[string]any{"kind": "write", "lost": 1, "unconfirmed": 0}); err == nil || err.Code != ipc.CodeConflict {
		t.Fatalf("stale write count: %v", err)
	}
	if _, err := ui.call(t, "notice.dismiss", map[string]any{"kind": "last"}); err != nil {
		t.Fatalf("consent_needed dismiss last: %v", err)
	}
	if _, err := ui.call(t, "notice.dismiss", map[string]any{"kind": "settled"}); err != nil {
		t.Fatalf("consent_needed dismiss settled: %v", err)
	}
	e.sup.Stop()
	e.waitPhase(supervisor.Stopping)
	if _, err := ui.call(t, "notice.dismiss", map[string]any{"kind": "last"}); err == nil || err.Code != ipc.CodeUnavailable {
		t.Fatalf("stopping phase: %v", err)
	}
}

func TestDaysRead121DayHistoryBeforeConsent(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	const consentAt = "2026-12-20T10:59:05+08:00"
	dir := t.TempDir()

	// Seed settings with consent.at on 2026-12-20 and a clean prior exit.
	cfg := settings.Default()
	cfg.Consent = settings.Consent{Granted: true, At: consentAt, TextVersion: settings.ConsentTextVersion}
	cfg.Paused = true
	cfg.Apps = []settings.App{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
	if err := (settings.State{Dir: filepath.Join(dir, "state")}).WriteLastExit(settings.LastExit{Reason: "ok", At: consentAt}); err != nil {
		t.Fatal(err)
	}
	if _, err := (&settings.Store{Path: filepath.Join(dir, "settings.json")}).Save(cfg); err != nil {
		t.Fatal(err)
	}

	// Seed 109 active historical days across 2026-08-25..2026-12-23 (121 calendar days).
	st, err := activity.Open(filepath.Join(dir, "ohmytai.db"), activity.Rules{
		Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}},
	})
	if err != nil {
		t.Fatal(err)
	}
	firstDay := time.Date(2026, 8, 25, 10, 0, 0, 0, cst)
	var batch []activity.Event
	wantDays := 0
	for i := 0; i < 121; i++ {
		if i%10 == 5 {
			continue // leave 12 empty days -> 109 active days across 121-day span
		}
		start := firstDay.AddDate(0, 0, i)
		batch = append(batch, activity.Event{Start: start, End: start.Add(15 * time.Minute), App: "Editor", State: activity.Active})
		wantDays++
	}
	if err := st.Record(t.Context(), batch...); err != nil {
		t.Fatal(err)
	}
	if err := st.CloseContext(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Start full supervisor + hostapi + IPC stack with production ReadShare (300ms).
	e := &env{t: t, dir: dir, feed: &feed{in: make(chan observe.Sample, 64)}, ui: ipc.NewMemListener(), ctl: ipc.NewMemListener(), res: make(chan supervisor.Result, 1)}
	z := zone.Fixed(cst)
	var api *API
	d := supervisor.Deps{
		DBPath:    filepath.Join(dir, "ohmytai.db"),
		EnsureDir: func() error { return nil },
		Lock:      func() (func() error, error) { return func() error { return nil }, nil },
		Settings:  &settings.Store{Path: filepath.Join(dir, "settings.json")},
		State:     settings.State{Dir: filepath.Join(dir, "state")},
		Open:      activity.Open,
		Start: func(ctx context.Context, s *activity.Store, c collector.Config) (*collector.Session, error) {
			return collector.StartSource(ctx, s, e.feed, c.Paused)
		},
		Zone:      z,
		Autostart: func(bool) error { return nil },
		OnStatus:  func(s supervisor.Status) { api.OnStatus(s) },
		OnChange:  func(c collector.Change, g uint64) { api.OnChange(c, g) },
		T:         supervisor.DefaultTimings(),
	}
	e.sup = supervisor.New(d)
	api = New(e.sup, z, &fakeUI{})
	e.api = api
	uiSrv := &ipc.Server{Kind: ipc.PipeUI, Build: "b", Epoch: "ep", Caps: Caps, Limits: ipc.UILimits(), Handler: api, Admit: api.Admit, Attach: api.Attach, Detach: api.Detach}
	go uiSrv.Serve(e.ui)
	go func() { e.res <- e.sup.Run() }()
	t.Cleanup(func() {
		e.sup.Stop()
		select {
		case <-e.res:
		case <-time.After(5 * time.Second):
		}
		e.ui.Close()
		e.ctl.Close()
	})

	e.waitPhase(supervisor.Paused)
	ui := e.dial(ipc.RoleUI)

	// status.get reports earliest history date while settings.json keeps consent.at intact.
	rawStatus, ipcErr := ui.call(t, "status.get", nil)
	if ipcErr != nil {
		t.Fatal(ipcErr)
	}
	var gotStatus supervisor.Status
	if err := json.Unmarshal(rawStatus, &gotStatus); err != nil {
		t.Fatal(err)
	}
	if gotStatus.FirstDate != "2026-08-25" {
		t.Fatalf("status.get firstDate = %q, want 2026-08-25", gotStatus.FirstDate)
	}
	lr, err := (&settings.Store{Path: filepath.Join(dir, "settings.json")}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if lr.Settings.Consent.At != consentAt {
		t.Fatalf("settings.json consent.at = %q, want %q", lr.Settings.Consent.At, consentAt)
	}

	// Read the full 121-day window via days.read, paging backwards on From just like the UI.
	const from, to = "2026-08-25", "2026-12-23"
	seen := map[string]int64{}
	for end := to; end >= from; {
		raw, ipcErr := ui.call(t, "days.read", map[string]any{"from": from, "to": end, "zoneRev": 1})
		if ipcErr != nil {
			t.Fatalf("days.read %s..%s: %v", from, end, ipcErr)
		}
		var part supervisor.DaysResult
		if err := json.Unmarshal(raw, &part); err != nil {
			t.Fatal(err)
		}
		if part.From < from || part.From > end {
			t.Fatalf("invalid part.From=%q for %s..%s", part.From, from, end)
		}
		for _, day := range part.Days {
			var sec int64
			for r := range slices.Chunk(day.Runs, 3) {
				sec += r[2]
			}
			seen[day.Date] = sec
		}
		if part.From == from {
			break
		}
		prev, err := time.Parse(time.DateOnly, part.From)
		if err != nil {
			t.Fatal(err)
		}
		end = prev.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	if len(seen) != wantDays {
		t.Fatalf("got %d active days across 121-day span, want %d", len(seen), wantDays)
	}
	if seen["2026-08-25"] != 900 || seen["2026-12-19"] != 900 || seen["2026-12-23"] != 900 {
		t.Fatalf("unexpected sample totals: aug25=%d dec19=%d dec23=%d", seen["2026-08-25"], seen["2026-12-19"], seen["2026-12-23"])
	}
}
