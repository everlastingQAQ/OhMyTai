package bg

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/instance"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/uiproc"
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

type proc struct{ exit chan int }

func (p *proc) PID() uint32        { return 0 } // MemListener connections report pid 0
func (p *proc) Wait() (int, error) { return <-p.exit, nil }
func (p *proc) Kill() error        { p.exit <- 1; return nil }

type world struct {
	t      *testing.T
	layout paths.Layout
	ui     *ipc.MemListener
	ctl    *ipc.MemListener
	feed   *feed
	host   chan *Host
	code   chan int
	spawns chan *proc
}

func launch(t *testing.T, dir string, fromUser bool, edits ...func(*Options, *world)) *world {
	w := &world{t: t, layout: paths.In(dir), ui: ipc.NewMemListener(), ctl: ipc.NewMemListener(),
		feed: &feed{in: make(chan observe.Sample, 4096)}, host: make(chan *Host, 1), code: make(chan int, 1), spawns: make(chan *proc, 4)}
	o := Options{
		Build: "test", FromUser: fromUser, Layout: &w.layout, Zone: zone.Fixed(time.UTC),
		Start: func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error) {
			return collector.StartSource(ctx, st, w.feed, cfg.Paused)
		},
		Listen: func(kind string) (ipc.Listener, error) {
			if kind == ipc.PipeUI {
				return w.ui, nil
			}
			return w.ctl, nil
		},
		Spawn:    func() (uiproc.Proc, error) { p := &proc{exit: make(chan int, 1)}; w.spawns <- p; return p, nil },
		WebView2: func() bool { return true },
		Ready:    func(h *Host) { w.host <- h },
		Timings:  fastTimings(),
		// Not the language of the machine the tests run on.
		SystemLanguage: func() string { return "zh-CN" },
	}
	for _, edit := range edits {
		edit(&o, w)
	}
	go func() { w.code <- Run(o) }()
	return w
}

func (w *world) dial(role string) *ipc.Client {
	l := w.ui
	if role == ipc.RoleActivate {
		l = w.ctl
	}
	conn, err := l.Dial()
	if err != nil {
		w.t.Fatal(err)
	}
	c, err := ipc.Dial(conn, role, "test", 16<<20, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return c
}

func call(t *testing.T, c *ipc.Client, m string, p any, out any) {
	t.Helper()
	raw, e := c.Call(context.Background(), m, p)
	if e != nil {
		t.Fatalf("%s: %+v", m, e)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatal(err)
		}
	}
}

func waitPhase(t *testing.T, h *Host, p string) supervisor.Status {
	t.Helper()
	for range 1000 {
		if st := h.Sup.Status(); st.Phase == p {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("phase %s not reached: %+v", p, h.Sup.Status())
	return supervisor.Status{}
}

// The composed background on Linux: first run asks for consent and opens
// the window once; the page adds an app and grants consent; synthetic
// samples reach the real Store and come back through day.read (V2); the
// tray stop drains, writes last-exit, clears the marker and frees the lock.
// A second run starts recording directly from the saved consent.
func TestComposedFirstRunToExit(t *testing.T) {
	dir := t.TempDir()
	w := launch(t, dir, true)
	h := <-w.host
	waitPhase(t, h, supervisor.ConsentNeeded)
	select {
	case <-w.spawns:
	case <-time.After(3 * time.Second):
		t.Fatal("the window was not opened on a direct start")
	}
	ui := w.dial(ipc.RoleUI)
	defer ui.Close()
	call(t, ui, "ui.ready", nil, nil)
	if s := h.UI.Snapshot(); s.State != uiproc.Ready {
		t.Fatalf("ui %+v", s)
	}
	var sv supervisor.SettingsView
	call(t, ui, "settings.get", nil, &sv)
	call(t, ui, "settings.update", map[string]any{"rev": sv.Rev, "patch": map[string]any{
		"apps": []map[string]string{{"exe": "editor.exe", "name": "Editor", "category": "Work"}}}}, nil)
	var st supervisor.Status
	call(t, ui, "status.get", nil, &st)
	call(t, ui, "consent.grant", map[string]any{"statusRev": st.StatusRev, "textVersion": settings.ConsentTextVersion}, nil)
	waitPhase(t, h, supervisor.Recording)

	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for i := -1; i <= 30; i++ {
		tick := uint64(100000 + (i+1000)*1000)
		w.feed.in <- observe.Sample{At: at.Add(time.Duration(i) * time.Second), Tick: tick, Input: uint32(tick), App: "Editor"}
	}
	var zt zone.Table
	call(t, ui, "zone.get", nil, &zt)
	var total int64
	for range 200 {
		var rr struct {
			Day struct {
				Snapshot struct {
					Unified struct {
						TotalSeconds int64 `json:"totalSeconds"`
					} `json:"unified"`
				} `json:"snapshot"`
			} `json:"day"`
		}
		call(t, ui, "day.read", map[string]any{"date": "2026-12-01", "zoneRev": zt.ZoneRev}, &rr)
		total = rr.Day.Snapshot.Unified.TotalSeconds
		if total >= 29 { // the last second is flushed by the stop
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if total != 29 {
		t.Fatalf("V2 total before stop %d", total)
	}

	// activation while running focuses the existing window
	act := w.dial(ipc.RoleActivate)
	var shown struct{ Action string }
	call(t, act, "ui.show", nil, &shown)
	act.Close()
	if shown.Action != "focused" {
		t.Fatal(shown)
	}

	h.Sup.Stop()
	select {
	case code := <-w.code:
		if code != 0 {
			t.Fatal("exit", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no exit")
	}
	state := settings.State{Dir: w.layout.State}
	if le := state.ReadLastExit(); le == nil || le.Reason != "ok" || state.MarkerPresent() {
		t.Fatalf("last-exit %+v marker %v", le, state.MarkerPresent())
	}
	rel, err := instance.Lock(w.layout.Lock)
	if err != nil {
		t.Fatal("lock not released", err)
	}
	_ = rel()
	if got := dayTotal(t, w.layout.DB, "2026-12-01"); got != 30 {
		t.Fatalf("V2 total after the draining stop %d", got)
	}

	// second run: consent kept, no window without a direct start
	w2 := launch(t, dir, false)
	h2 := <-w2.host
	waitPhase(t, h2, supervisor.Recording)
	select {
	case <-w2.spawns:
		t.Fatal("--background opened a window")
	case <-time.After(300 * time.Millisecond):
	}
	h2.Sup.Stop()
	if code := <-w2.code; code != 0 {
		t.Fatal(code)
	}
}

func dayTotal(t *testing.T, path, date string) int64 {
	t.Helper()
	st, err := activity.Open(path, activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := st.CloseContext(context.Background()); err != nil {
			t.Fatal(err)
		}
	}()
	d, err := dayview.ReadDay(context.Background(), st, date, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	return d.Snapshot.Unified.TotalSeconds
}

// Two backgrounds on one data directory: the second waits in standby,
// writes nothing shared, and takes over after the first exits.
func TestComposedStandby(t *testing.T) {
	dir := t.TempDir()
	s := settings.Default()
	s.Consent = settings.Consent{Granted: true, At: "2026-12-01T00:00:00Z", TextVersion: settings.ConsentTextVersion}
	s.Paused = false
	s.Apps = []settings.App{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
	if err := paths.Ensure(paths.In(dir), ""); err != nil {
		t.Fatal(err)
	}
	// A synthetic, clean prior run. Missing exit evidence counts as unproven.
	if err := (settings.State{Dir: paths.In(dir).State}).WriteLastExit(settings.LastExit{Reason: "ok", At: s.Consent.At}); err != nil {
		t.Fatal(err)
	}
	if _, err := (&settings.Store{Path: paths.In(dir).Settings}).Save(s); err != nil {
		t.Fatal(err)
	}
	a := launch(t, dir, false)
	ha := <-a.host
	waitPhase(t, ha, supervisor.Recording)
	b := launch(t, dir, false)
	hb := <-b.host
	waitPhase(t, hb, supervisor.Standby)
	ha.Sup.Stop()
	if code := <-a.code; code != 0 {
		t.Fatal(code)
	}
	for range 400 {
		if hb.Sup.Status().Phase == supervisor.Recording {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st := hb.Sup.Status(); st.Phase != supervisor.Recording {
		t.Fatalf("standby did not take over: %s", st.Phase)
	}
	hb.Sup.Stop()
	<-b.code
}

func fastTimings() supervisor.Timings {
	t := supervisor.DefaultTimings()
	t.StandbyRetry, t.SettingsRetry, t.WaitStep = 50*time.Millisecond, 50*time.Millisecond, 100*time.Millisecond
	t.StopReadWait = 300 * time.Millisecond
	return t
}
