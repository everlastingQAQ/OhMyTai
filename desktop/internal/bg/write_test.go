package bg

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
)

func TestStartupWarningKeepsFailureAndRecovery(t *testing.T) {
	reason := "write_failed"
	st := supervisor.Status{Phase: supervisor.Paused, Unclean: true, Paused: true, Consent: true, LastExit: &reason, LastLost: 2, LastUnconfirmed: 4}
	text := startupNotice(st)
	for _, part := range []string{"写入出错", "丢失 2 秒", "4 秒尚未确认"} {
		if !strings.Contains(text, part) {
			t.Fatal(text)
		}
	}
	if strings.Contains(text, "暂停") {
		t.Fatal("the user's own pause is put down to the last run: " + text)
	}
	st.Held = true
	if text = startupNotice(st); !strings.Contains(text, "丢失 2 秒") || !strings.HasSuffix(text, unsavedPause.In(lang.ZH)) {
		t.Fatal(text)
	}
	st.Phase = supervisor.RecoveryNeed // nothing to press there
	if text = startupNotice(st); strings.Contains(text, "继续") {
		t.Fatal(text)
	}
	st.Phase, st.Held = supervisor.Paused, false
	st.Phase, st.Paused = supervisor.Recording, false
	if text = startupNotice(st); !strings.Contains(text, "丢失 2 秒") || !strings.HasSuffix(text, "已自动继续记录。") {
		t.Fatal(text)
	}
	st.Settings, st.Consent, st.Phase = "reset", false, supervisor.ConsentNeeded
	if text = startupNotice(st); !strings.Contains(text, "重新同意") || strings.Contains(text, "继续") {
		t.Fatal(text)
	}
}

type heldSource struct {
	*feed
	release <-chan struct{}
}

func (f heldSource) Run(ctx context.Context, sink observe.Sink) error {
	err := f.feed.Run(ctx, sink)
	<-f.release
	return err
}

// S6b: reject the actual final SQLite batch and hold the provider beyond
// WaitWrites. Observe the real store on both sides of Done.
func TestFinalWriteFailureWarnsOnce(t *testing.T) {
	dir := t.TempDir()
	layout := paths.In(dir)
	set := settings.Default()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	set.Consent = settings.Consent{Granted: true, At: at.Format(time.RFC3339), TextVersion: settings.ConsentTextVersion}
	set.Paused = false
	set.Apps = []settings.App{{Exe: "editor.exe", Name: "Editor", Category: "Work"}}
	state := settings.State{Dir: layout.State}
	if err := state.WriteLastExit(settings.LastExit{Reason: "ok", At: set.Consent.At}); err != nil {
		t.Fatal(err)
	}
	if _, err := (&settings.Store{Path: layout.Settings}).Save(set); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var st *activity.Store
	var sess *collector.Session
	warnings := make(chan string, 4)
	w := launch(t, dir, false, func(o *Options, w *world) {
		o.Warn = func(msg string) { warnings <- msg }
		o.Start = func(ctx context.Context, store *activity.Store, cfg collector.Config) (*collector.Session, error) {
			st = store
			var err error
			sess, err = collector.StartSource(ctx, store, heldSource{w.feed, release}, cfg.Paused)
			return sess, err
		}
	})
	h := <-w.host
	waitPhase(t, h, supervisor.Recording)
	for i := -1; i <= 5; i++ {
		tick := uint64(100000 + (i+1000)*1000)
		w.feed.in <- observe.Sample{At: at.Add(time.Duration(i) * time.Second), Tick: tick, Input: uint32(tick), App: "Editor"}
	}
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline) && (st.Activity().Op != "" || sess.WriteState().PendingSeconds != 6); {
		time.Sleep(2 * time.Millisecond)
	}
	if sess.WriteState().PendingSeconds != 6 {
		t.Fatal("not queued")
	}
	// The database is disposable. This is not a migration or a real user file.
	db, err := sql.Open("sqlite", layout.DB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("PRAGMA user_version=2"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	h.Sup.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err = sess.WaitWrites(ctx); !errors.Is(err, collector.ErrWrite) {
		t.Fatal(err)
	}
	select {
	case <-sess.Done():
		t.Fatal("provider returned early")
	default:
	}
	wr, err := st.Writer()
	if err != nil {
		t.Fatal("store closed before Done", err)
	}
	wr.Release()
	if len(warnings) > 0 || !state.MarkerPresent() {
		t.Fatal("premature handoff")
	}
	close(release)
	select {
	case code := <-w.code:
		if code != 10 {
			t.Fatal(code)
		}
	case <-ctx.Done():
		t.Fatal("no exit")
	}
	if _, err = st.Writer(); !errors.Is(err, activity.ErrClosed) {
		t.Fatal("not closed", err)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings=%d", len(warnings))
	}
	msg := <-warnings
	if !strings.Contains(msg, "丢失 6 秒") {
		t.Fatal(msg)
	}
	le := state.ReadLastExit()
	if le == nil || le.Code != 10 || le.Reason != "write_failed" || le.Lost != 6 || le.Unconfirmed != 0 || le.LastClass != "permanent" || len(le.Faults) != 2 || state.MarkerPresent() {
		t.Fatal(le)
	}
	t.Logf("WaitWrites=ErrWrite < provider release < Done < closed, alerts=1, C/L/N=%d/%d/%d, faults=%+v", le.Committed, le.Lost, le.Unconfirmed, le.Faults)
}
