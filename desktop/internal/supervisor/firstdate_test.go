package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/zone"
)

func writeConsentedAt(t *testing.T, dir, consentAt string, paused bool) {
	t.Helper()
	st := &settings.Store{Path: filepath.Join(dir, "settings.json")}
	s := settings.Default()
	s.Consent = settings.Consent{Granted: true, At: consentAt, TextVersion: settings.ConsentTextVersion}
	s.Paused = paused
	s.Apps = []settings.App{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := (settings.State{Dir: filepath.Join(dir, "state")}).WriteLastExit(settings.LastExit{Reason: "ok", At: consentAt}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Save(s); err != nil {
		t.Fatal(err)
	}
}

func TestFirstDateUsesEarlierHistoryWithoutMutatingConsent(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	const consentAt = "2026-12-20T10:59:05+08:00"
	r := newRig(t, "", nil)
	writeConsentedAt(t, r.dir, consentAt, true)

	rules := activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}}}
	r.fill(rules,
		// An earlier Stop row must be ignored when determining firstDate.
		activity.Event{
			Start: time.Date(2026, 1, 1, 8, 0, 0, 0, cst),
			End:   time.Date(2026, 1, 1, 8, 5, 0, 0, cst),
			State: activity.Paused,
		},
		// Imported historical foreground record earlier than consent.at.
		using("Editor", "", time.Date(2026, 8, 25, 9, 0, 0, 0, cst), 10*time.Minute),
		using("Editor", "", time.Date(2026, 12, 19, 18, 0, 0, 0, cst), 15*time.Minute),
	)

	d := r.deps()
	d.Zone = zone.Fixed(cst)
	s := r.run(d)
	st := r.waitPhase(Paused)

	if st.FirstDate != "2026-08-25" {
		t.Fatalf("FirstDate = %q, want 2026-08-25", st.FirstDate)
	}

	// settings.json consent.at and ConsentTextVersion must remain completely untouched.
	lr, err := (&settings.Store{Path: filepath.Join(r.dir, "settings.json")}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if lr.Settings.Consent.At != consentAt || lr.Settings.Consent.TextVersion != settings.ConsentTextVersion {
		t.Fatalf("consent mutated: %+v", lr.Settings.Consent)
	}

	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}

func TestFirstDateStaysConsentWhenEmptyOrLaterOrStopOnly(t *testing.T) {
	const consentAt = "2026-12-20T10:59:05Z"
	rules := activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}}}

	cases := []struct {
		name   string
		events []activity.Event
	}{
		{"empty", nil},
		{"stop_and_silent_earlier", []activity.Event{
			{Start: time.Date(2026, 8, 25, 8, 0, 0, 0, time.UTC), End: time.Date(2026, 8, 25, 8, 5, 0, 0, time.UTC), State: activity.Locked},
			{Start: time.Date(2026, 8, 26, 8, 0, 0, 0, time.UTC), End: time.Date(2026, 8, 26, 8, 5, 0, 0, time.UTC), State: activity.BackgroundAudio},
		}},
		{"later_than_consent", []activity.Event{
			using("Editor", "", time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC), 5*time.Minute),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeConsentedAt(t, r.dir, consentAt, true)
			if len(tc.events) > 0 {
				r.fill(rules, tc.events...)
			}
			s := r.run(r.deps())
			st := r.waitPhase(Paused)
			if st.FirstDate != "2026-12-20" {
				t.Fatalf("%s: FirstDate = %q, want 2026-12-20", tc.name, st.FirstDate)
			}
			s.Stop()
			if _, ok := r.waitResult(5 * time.Second); !ok {
				t.Fatal("shutdown timeout")
			}
		})
	}
}

func TestFirstDateZoneSwitchAcrossMidnightFromCache(t *testing.T) {
	r := newRig(t, "", nil)
	writeConsentedAt(t, r.dir, "2026-12-20T10:00:00Z", true)
	rules := activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}}}
	// 2026-08-25 01:00 UTC is 2026-08-24 20:00 in UTC-5 and 2026-08-25 09:00 in UTC+8.
	r.fill(rules, using("Editor", "", time.Date(2026, 8, 25, 1, 0, 0, 0, time.UTC), 5*time.Minute))

	fp, loc := "utc", time.UTC
	d := r.deps()
	d.Zone = zone.New(func() (string, *time.Location, error) { return fp, loc, nil })
	s := r.run(d)
	st := r.waitPhase(Paused)
	if st.FirstDate != "2026-08-25" {
		t.Fatalf("UTC FirstDate = %q, want 2026-08-25", st.FirstDate)
	}

	fp, loc = "west", time.FixedZone("west", -5*3600)
	if !d.Zone.Check() || s.Status().FirstDate != "2026-08-24" {
		t.Fatalf("UTC-5 FirstDate = %q, want 2026-08-24", s.Status().FirstDate)
	}

	fp, loc = "east", time.FixedZone("east", 8*3600)
	if !d.Zone.Check() || s.Status().FirstDate != "2026-08-25" {
		t.Fatalf("UTC+8 FirstDate = %q, want 2026-08-25", s.Status().FirstDate)
	}

	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}

func TestFirstDateRefreshesAcrossCloseAndReopen(t *testing.T) {
	r := newRig(t, "", nil)
	writeConsentedAt(t, r.dir, "2026-12-20T10:00:00Z", true)
	rules := activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}}}
	r.fill(rules, using("Editor", "", time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC), 5*time.Minute))

	// Intercept the second Open (reopen after a settings update) to insert an
	// even earlier record on disk before reopening, proving the cache refreshes.
	openCount := 0
	r.open = func(path string, openRules activity.Rules) (*activity.Store, error) {
		openCount++
		if openCount == 2 {
			st, err := activity.Open(path, openRules)
			if err != nil {
				return nil, err
			}
			if err := st.Record(context.Background(), using("Editor", "", time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC), 5*time.Minute)); err != nil {
				_ = st.Close()
				return nil, err
			}
			if err := st.CloseContext(context.Background()); err != nil {
				return nil, err
			}
		}
		return activity.Open(path, openRules)
	}

	s := r.run(r.deps())
	st := r.waitPhase(Paused)
	if st.FirstDate != "2026-10-01" || st.StoreGen != 1 {
		t.Fatalf("initial open: %+v", st)
	}

	// Trigger closeAsync("reopen") via an app catalog update.
	sv, e := s.SettingsGet()
	if e != nil {
		t.Fatal(e)
	}
	apps := []AppPatch{
		{Exe: "editor.exe", Name: "Editor", Category: "Work"},
		{Exe: "chat.exe", Name: "Chat", Category: "Communication"},
	}
	res, e := s.Control(t.Context(), t.Context()).SettingsUpdate(sv.Rev, Patch{Apps: &apps})
	if e != nil || !res.Reconfiguring {
		t.Fatalf("SettingsUpdate: res=%+v err=%v", res, e)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur := s.Status()
		if cur.Phase == Paused && cur.StoreGen == 2 {
			if cur.FirstDate != "2026-08-25" {
				t.Fatalf("after reopen: FirstDate = %q, want 2026-08-25", cur.FirstDate)
			}
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if cur := s.Status(); cur.StoreGen != 2 || cur.FirstDate != "2026-08-25" {
		t.Fatalf("reopen did not refresh FirstDate: %+v", cur)
	}

	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}

func TestFirstDateClearsOnCloseToErrorAndUpdatesOnLateWrite(t *testing.T) {
	r := newRig(t, "", nil)
	writeConsentedAt(t, r.dir, "2026-12-20T10:00:00Z", false)
	s := r.run(r.deps())
	st := r.waitPhase(Recording)
	if st.FirstDate != "2026-12-20" {
		t.Fatalf("initial FirstDate = %q, want 2026-12-20", st.FirstDate)
	}

	// A late historical batch written before consent.at updates FirstDate monotonically.
	r.push(time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC), 20)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s.Status().FirstDate == "2026-09-10" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := s.Status().FirstDate; got != "2026-09-10" {
		t.Fatalf("after late write: FirstDate = %q, want 2026-09-10", got)
	}

	// Closing the store to StorageError clears cached earliest back to consent.at.
	s.closeAsync("storage_error")
	errSt := r.waitPhase(StorageError)
	if errSt.FirstDate != "2026-12-20" {
		t.Fatalf("after close to StorageError: FirstDate = %q, want 2026-12-20", errSt.FirstDate)
	}

	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}

func TestBeginOpenTransientEarliestDegradesAndSelfHeals(t *testing.T) {
	rules := activity.Rules{Apps: map[string]activity.Rule{"Editor": {Category: activity.Work}}}
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"busy", activity.ErrBusy},
		{"transient_storage", activity.ErrStorage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeConsentedAt(t, r.dir, "2026-12-20T10:00:00Z", false)
			r.fill(rules, using("Editor", "", time.Date(2026, 8, 25, 9, 0, 0, 0, time.UTC), 5*time.Minute))

			var calls atomic.Int32
			d := r.deps()
			d.ReadEarliest = func(ctx context.Context, st *activity.Store) (time.Time, bool, error) {
				if calls.Add(1) == 1 {
					return time.Time{}, false, tc.err
				}
				return st.Earliest(ctx)
			}

			s := r.run(d)
			st := r.waitPhase(Recording)
			if st.FirstDate != "2026-12-20" {
				t.Fatalf("degraded FirstDate = %q, want 2026-12-20", st.FirstDate)
			}

			// A subsequent normal live commit (after consent.at) triggers a single
			// self-healing Earliest probe and restores the historical FirstDate.
			r.push(time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC), 20)
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if s.Status().FirstDate == "2026-08-25" {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if got := s.Status().FirstDate; got != "2026-08-25" {
				t.Fatalf("after self-heal commit: FirstDate = %q, want 2026-08-25", got)
			}
			afterHeal := calls.Load()
			if afterHeal != 2 {
				t.Fatalf("ReadEarliest calls = %d, want 2", afterHeal)
			}

			// Once healed, further forward commits stay on the fast path without
			// querying Earliest again. Push monotonically advancing ticks so the
			// second batch is accepted and committed by the timeline.
			beforeSecond := s.Status().Write.Committed
			secondStart := time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC)
			for i := -1; i <= 20; i++ {
				tick := uint64(100000 + (1000+3600+i)*1000)
				r.feed.in <- observe.Sample{
					At:    secondStart.Add(time.Duration(i) * time.Second),
					Tick:  tick,
					Input: uint32(tick),
					App:   "Editor",
				}
			}
			wantCommitted := max(beforeSecond+15, 30)
			commitDeadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(commitDeadline) {
				if s.Status().Write.Committed >= wantCommitted {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if got := s.Status().Write.Committed; got < wantCommitted {
				t.Fatalf("second batch did not commit: Write.Committed = %d, want >= %d", got, wantCommitted)
			}
			if calls.Load() != afterHeal {
				t.Fatalf("ReadEarliest called again after heal: %d > %d", calls.Load(), afterHeal)
			}

			s.Stop()
			if _, ok := r.waitResult(5 * time.Second); !ok {
				t.Fatal("shutdown timeout")
			}
		})
	}
}

func TestBeginOpenFatalEarliestErrorStillBlocksStartup(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		wantPhase string
		wantCode  string
	}{
		{"incompatible", activity.ErrIncompatible, RecoveryNeed, "recovery_needed"},
		{"recovery_needed", activity.ErrRecoveryNeeded, RecoveryNeed, "recovery_needed"},
		{"replaced", activity.ErrReplaced, RecoveryNeed, "replaced"},
		{"untrusted", activity.ErrUntrusted, StorageError, "write"},
		{"permanent", activity.ErrPermanent, StorageError, "storage"},
		{"closed", activity.ErrClosed, StorageError, "storage"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeConsentedAt(t, r.dir, "2026-12-20T10:00:00Z", false)
			d := r.deps()
			d.ReadEarliest = func(context.Context, *activity.Store) (time.Time, bool, error) {
				return time.Time{}, false, tc.err
			}

			s := r.run(d)
			st := r.waitPhase(tc.wantPhase)
			if st.Code != tc.wantCode {
				t.Fatalf("%s: phase=%q code=%q, want code=%q", tc.name, st.Phase, st.Code, tc.wantCode)
			}
			if r.starts.Load() != 0 {
				t.Fatalf("%s: collector Start called %d times on fatal earliest error", tc.name, r.starts.Load())
			}

			s.Stop()
			if _, ok := r.waitResult(5 * time.Second); !ok {
				t.Fatal("shutdown timeout")
			}
		})
	}
}
