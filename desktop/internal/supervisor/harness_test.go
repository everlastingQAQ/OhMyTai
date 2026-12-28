package supervisor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/zone"
)

// feed is a synthetic observe.Source. Tests push samples; the source
// submits them with the current gate. It can refuse to return after
// cancellation until released (a blocked provider, T-S5) or fail (T-S7).
type feed struct {
	in      chan observe.Sample
	hold    chan struct{} // if non-nil, Run returns only after it closes
	fail    error         // returned at once
	started chan struct{}
	ran     atomic.Int32
}

func newFeed() *feed {
	return &feed{in: make(chan observe.Sample, 4096), started: make(chan struct{}, 16)}
}

func (f *feed) Run(ctx context.Context, sink observe.Sink) error {
	f.ran.Add(1)
	select {
	case f.started <- struct{}{}:
	default:
	}
	if f.fail != nil {
		return f.fail
	}
	defer func() {
		if f.hold != nil {
			<-f.hold
		}
	}()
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

// lockTable is an in-process stand-in for instance.lock shared by tests.
type lockTable struct {
	mu   sync.Mutex
	held bool
	rels atomic.Int32
}

func (l *lockTable) acquire() (func() error, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held {
		return nil, ErrLocked
	}
	l.held = true
	return func() error {
		l.mu.Lock()
		l.held = false
		l.mu.Unlock()
		l.rels.Add(1)
		return nil
	}, nil
}

type rig struct {
	t      *testing.T
	dir    string
	sup    *Supervisor
	feed   *feed
	lock   *lockTable
	opens  atomic.Int32
	starts atomic.Int32
	open   func(string, activity.Rules) (*activity.Store, error)
	start  func(context.Context, *activity.Store, collector.Config) (*collector.Session, error)
	result chan Result
	mu     sync.Mutex
	stats  []Status
	chgs   []collector.Change
}

func fast() Timings {
	return Timings{StandbyRetry: 50 * time.Millisecond, SettingsRetry: 50 * time.Millisecond,
		ReadBudget: 200 * time.Millisecond, ReadStall: 400 * time.Millisecond, StopReadWait: 300 * time.Millisecond,
		WaitStep: 100 * time.Millisecond, SourceBackoff: []time.Duration{20 * time.Millisecond, 40 * time.Millisecond, 60 * time.Millisecond},
		SourceWindow: 10 * time.Second}
}

func newRig(t *testing.T, dir string, lock *lockTable) *rig {
	t.Helper()
	if dir == "" {
		dir = t.TempDir()
	}
	if lock == nil {
		lock = &lockTable{}
	}
	r := &rig{t: t, dir: dir, feed: newFeed(), lock: lock, result: make(chan Result, 1)}
	r.open = activity.Open
	r.start = func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error) {
		if len(cfg.Programs) == 0 && cfg.Resolve == nil {
			return collector.Start(ctx, st, cfg) // the real validation (T-S10)
		}
		return collector.StartSource(ctx, st, r.feed, cfg.Paused)
	}
	return r
}

func (r *rig) deps() Deps {
	return Deps{
		DBPath:    filepath.Join(r.dir, "ohmytai.db"),
		IconsDir:  filepath.Join(r.dir, "icons"),
		EnsureDir: func() error { return os.MkdirAll(r.dir, 0o700) },
		Lock:      r.lock.acquire,
		Settings:  &settings.Store{Path: filepath.Join(r.dir, "settings.json")},
		State:     settings.State{Dir: filepath.Join(r.dir, "state")},
		Open: func(p string, rules activity.Rules) (*activity.Store, error) {
			r.opens.Add(1)
			return r.open(p, rules)
		},
		Start: func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error) {
			r.starts.Add(1)
			return r.start(ctx, st, cfg)
		},
		Zone:      zone.Fixed(time.UTC),
		Autostart: func(bool) error { return nil },
		OnStatus: func(s Status) {
			r.mu.Lock()
			r.stats = append(r.stats, s)
			r.mu.Unlock()
		},
		OnChange: func(c collector.Change, _ uint64) {
			r.mu.Lock()
			r.chgs = append(r.chgs, c)
			r.mu.Unlock()
		},
		T: fast(),
	}
}

func (r *rig) run(d Deps) *Supervisor {
	r.sup = New(d)
	go func() { r.result <- r.sup.Run() }()
	return r.sup
}

func (r *rig) waitPhase(phases ...string) Status {
	r.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st := r.sup.Status()
		for _, p := range phases {
			if st.Phase == p {
				return st
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatalf("phase %v not reached; now %+v", phases, r.sup.Status())
	return Status{}
}

func (r *rig) waitResult(d time.Duration) (Result, bool) {
	select {
	case res := <-r.result:
		return res, true
	case <-time.After(d):
		return Result{}, false
	}
}

// writeSettings puts a consented settings file with one app on disk.
func writeSettings(t *testing.T, dir string, paused bool) {
	t.Helper()
	st := &settings.Store{Path: filepath.Join(dir, "settings.json")}
	s := settings.Default()
	s.Consent = settings.Consent{Granted: true, At: "2026-12-01T00:00:00Z", TextVersion: settings.ConsentTextVersion}
	s.Paused = paused
	s.Apps = []settings.App{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// A synthetic, clean prior run. Missing exit evidence counts as unproven.
	if err := (settings.State{Dir: filepath.Join(dir, "state")}).WriteLastExit(settings.LastExit{Reason: "ok", At: s.Consent.At}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Save(s); err != nil {
		t.Fatal(err)
	}
}

// push submits n consecutive active seconds starting at at (plus a leading
// baseline sample, as in the backend tests).
func (r *rig) push(at time.Time, n int) {
	for i := -1; i <= n; i++ {
		tick := uint64(100000 + (i+1000)*1000)
		r.feed.in <- observe.Sample{At: at.Add(time.Duration(i) * time.Second), Tick: tick, Input: uint32(tick), App: "Editor"}
	}
}

func dayTotal(t *testing.T, path string, date string) int64 {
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

var errSynthetic = errors.New("synthetic source failure")
