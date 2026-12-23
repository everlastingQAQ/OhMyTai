package supervisor

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
)

// Stop must revoke admission before returning while still joining every helper.
func TestStopAtStartupBoundaries(t *testing.T) {
	for _, point := range []string{"before_run", "ensure", "lock", "access", "recheck", "open", "start"} {
		t.Run(point, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeSettings(t, r.dir, false)
			d := r.deps()
			var locks atomic.Int32
			in, release := make(chan struct{}), make(chan struct{})
			block := func(stage string) {
				if point == stage {
					close(in)
					<-release
				}
			}
			d.EnsureDir = func() error { block("ensure"); return nil }
			d.Lock = func() (func() error, error) { locks.Add(1); block("lock"); return r.lock.acquire() }
			var checks int
			d.CheckStorage = func() error {
				checks++
				if checks == 1 {
					block("access")
				} else {
					block("recheck")
				}
				return nil
			}
			r.open = func(p string, rules activity.Rules) (*activity.Store, error) {
				block("open")
				return activity.Open(p, rules)
			}
			r.start = func(ctx context.Context, store *activity.Store, cfg collector.Config) (*collector.Session, error) {
				block("start")
				if !errors.Is(ctx.Err(), context.Canceled) {
					t.Error("Start lost lifetime cancellation")
				}
				return collector.StartSource(ctx, store, r.feed, cfg.Paused)
			}
			s := New(d)
			if point == "before_run" {
				s.Stop()
			}
			go func() { r.result <- s.Run() }()
			if point != "before_run" {
				select {
				case <-in:
				case <-time.After(5 * time.Second):
					t.Fatal("no startup")
				}
				s.Stop()
				if _, ok := r.waitResult(40 * time.Millisecond); ok {
					t.Fatal("stop did not join startup")
				}
				close(release)
			}
			out, ok := r.waitResult(5 * time.Second)
			if !ok || out.Code != 0 || r.feed.ran.Load() != 0 || s.Status().Phase != Stopping {
				t.Fatal(out, s.Status())
			}
			if locks.Load() != r.lock.rels.Load() || (point == "ensure" || point == "before_run") && locks.Load() != 0 {
				t.Fatal("late or lost lock")
			}
			if (point == "access" || point == "recheck") && r.opens.Load() != 0 {
				t.Fatal("Open after stop during access check")
			}
			if point != "start" && r.starts.Load() != 0 {
				t.Fatal("Start after stop")
			}
		})
	}
}

func TestOnlyOnePrepareOnRetry(t *testing.T) {
	r := newRig(t, "", nil)
	d := r.deps()
	var n atomic.Int32
	release := make(chan struct{})
	d.EnsureDir = func() error {
		if n.Add(1) == 1 {
			return errSynthetic
		}
		<-release
		return nil
	}
	s := r.run(d)
	st := r.waitPhase(StorageError)
	rev, e := s.Retry(st.StatusRev)
	if e != nil || rev <= st.StatusRev || s.Status().Phase != Starting {
		t.Fatal(rev, e, s.Status())
	}
	if _, e = s.Retry(st.StatusRev); e == nil || e.Code != ipc.CodeUnavailable {
		t.Fatal(e)
	}
	close(release)
	r.waitPhase(ConsentNeeded)
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok || n.Load() != 2 || r.lock.rels.Load() != 1 {
		t.Fatal(n.Load(), ok)
	}
}

func TestFailedOpenNeverHandsOff(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	r.open = func(string, activity.Rules) (*activity.Store, error) {
		return nil, errors.Join(activity.ErrRules, activity.ErrCloseFailed)
	}
	d := r.deps()
	s := r.run(d)
	st := r.waitPhase(StorageError, ConfigError)
	if st.Phase != StorageError || st.Code != "close_failed" {
		t.Fatal(st)
	}
	if _, e := s.Retry(st.StatusRev); e == nil {
		t.Fatal("retried an unproven close")
	}
	v, _ := s.SettingsGet()
	if _, e := s.SettingsUpdate(v.Rev, Patch{}); e == nil {
		t.Fatal("reconfigured an unproven close")
	}
	s.Stop()
	res, ok := r.waitResult(5 * time.Second)
	if !ok || res.Code != 12 || r.lock.rels.Load() != 0 || !d.State.MarkerPresent() || r.opens.Load() != 1 {
		t.Fatal(res)
	}
	if last := d.State.ReadLastExit(); last == nil || last.Code != 12 {
		t.Fatal(last)
	}
}

func TestEndSessionDeadlineIncludesPendingWrite(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	d := r.deps()
	s := r.run(d)
	r.waitPhase(Recording)
	s.exitMu.Lock()
	done := make(chan struct{})
	go func() { s.EndSession(30 * time.Millisecond); close(done) }()
	<-s.StopBegan()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		s.exitMu.Unlock()
		t.Fatal("blocked on file access past deadline")
	}
	if !d.State.MarkerPresent() || r.lock.rels.Load() != 0 {
		t.Error("handed off before last-exit")
	}
	s.exitMu.Unlock()
	if res, ok := r.waitResult(5 * time.Second); !ok || res.Code != 0 {
		t.Fatal(res)
	}
	if le := d.State.ReadLastExit(); le == nil || le.Reason != "ok" {
		t.Fatal(le)
	}
}

// Remaining S9 edges include waiting, restarting, failed start and retry.
func TestExitOtherPhases(t *testing.T) {
	for _, phase := range []string{Standby, Paused, Recording, SourceRetry, SourceError, StorageError, RecoveryNeed, ConfigError} {
		t.Run(phase, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeSettings(t, r.dir, phase == Paused)
			d := r.deps()
			if phase == Standby {
				r.lock.held = true
			}
			wantCode := 0
			switch phase {
			case SourceRetry, SourceError:
				wantCode = 11
				d.T.SourceBackoff = nil
				if phase == SourceRetry {
					d.T.SourceBackoff = []time.Duration{time.Hour}
				}
				r.feed.fail = errSynthetic
			case StorageError, RecoveryNeed, ConfigError:
				e := map[string]error{StorageError: activity.ErrStorage, RecoveryNeed: activity.ErrRecoveryNeeded, ConfigError: collector.ErrConfig}[phase]
				r.open = func(string, activity.Rules) (*activity.Store, error) { return nil, e }
			}
			s := r.run(d)
			r.waitPhase(phase)
			s.Stop()
			s.Stop()
			if res, ok := r.waitResult(5 * time.Second); !ok || res.Code != wantCode {
				t.Fatal(res)
			}
			releases := int32(1)
			if phase == Standby {
				releases = 0
			}
			if r.lock.rels.Load() != releases || d.State.MarkerPresent() {
				t.Fatal("handoff")
			}
			if _, e := s.ConsentGrant(s.Status().StatusRev, settings.ConsentTextVersion); e == nil || e.Code != ipc.CodeUnavailable {
				t.Fatal(e)
			}
		})
	}
}

type endingSource struct{ ended <-chan struct{} }

func (s endingSource) Run(ctx context.Context, _ observe.Sink) error {
	select {
	case <-s.ended:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// At shutdown the collector's window can hear about it before the tray's.
// That is not a failure, which would warn and pause at the next start.
func TestShutdownSeenBySourceFirst(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	ended := make(chan struct{})
	r.start = func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error) {
		return collector.StartSource(ctx, st, endingSource{ended}, cfg.Paused)
	}
	s := r.run(r.deps())
	r.waitPhase(Recording)
	close(ended)
	r.waitPhase(SourceRetry)
	s.EndSession(4 * time.Second)
	if res, ok := r.waitResult(5 * time.Second); !ok || res.Code != 0 {
		t.Fatal(res, ok)
	}
	next := newRig(t, r.dir, nil)
	s = next.run(next.deps())
	st := next.waitPhase(Recording, Paused)
	s.Stop()
	if _, ok := next.waitResult(5 * time.Second); !ok {
		t.Fatal("stop timeout")
	}
	if st.Phase != Recording || st.Unclean || st.LastExit == nil || *st.LastExit != "ok" {
		t.Fatal(st)
	}
}
