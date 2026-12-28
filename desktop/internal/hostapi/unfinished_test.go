package hostapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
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

// tear leaves dir as a power cut in the middle of a commit does: pages of the
// database written over, the journal still there. It returns what had been
// committed.
func tear(t *testing.T, dir string) string {
	t.Helper()
	from := paths.In(t.TempDir()).DB
	record(t, from, use("Editor", day, 10*time.Second))
	raw, err := sql.Open("sqlite", from)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	exec := func(query string) {
		if _, err := raw.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<1999)
		INSERT INTO spans(start_s,end_s,kind,stop_reason,app,domain,category)
		SELECT s.start_s+i*20, s.end_s+i*20, s.kind, s.stop_reason, s.app, s.domain, s.category FROM spans s, n`)
	committed := dump(t, from)
	exec("PRAGMA cache_size=1; BEGIN; DELETE FROM spans WHERE start_s % 3 = 0; UPDATE spans SET end_s = end_s + 1")
	db := paths.In(dir).DB
	for _, suffix := range []string{"", "-journal"} {
		b, err := os.ReadFile(from + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(db+suffix, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	exec("ROLLBACK")
	return committed
}

// stuck is a disk on which, from one step on, nothing can be changed until it
// is released, as when another program holds the files.
type stuck struct {
	mu       sync.Mutex
	from, n  int
	steps    []string
	released bool
}

// arm starts counting anew.
func (s *stuck) arm(from int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.from, s.n, s.steps, s.released = from, 0, nil, false
}

func (s *stuck) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.steps)
}

func (s *stuck) fault(step string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.steps = append(s.steps, step)
	s.n++
	if !s.released && s.n > s.from {
		return errors.New("held by another program")
	}
	return nil
}

func (s *stuck) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.released = true
}

// withSwapper starts a background whose recovery and resume work through sw.
func withSwapper(t *testing.T, dir string, o setup, sw swap.Swapper) *library {
	t.Helper()
	sw.Dir = dir
	return openWith(t, dir, o, func(d *supervisor.Deps) {
		d.Resume = sw.Resume
		d.Recover = func(ctx context.Context) (bool, error) {
			return recovery.Run(ctx, sw, "ohmytai.db", time.Now())
		}
	})
}

func (l *library) settled() supervisor.Status {
	l.t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		st := l.sup.Status()
		switch st.Phase {
		case supervisor.Recording, supervisor.StorageError, supervisor.RecoveryNeed:
			return st
		}
		if time.Now().After(end) {
			l.t.Fatal("not settled", st.Phase)
		}
	}
}

func (l *library) retry() supervisor.Status {
	l.t.Helper()
	before := l.sup.Status().StatusRev
	if _, e := l.page.call(l.t, "phase.retry", map[string]any{"statusRev": before}); e != nil {
		l.t.Fatal(e)
	}
	for end := time.Now().Add(20 * time.Second); l.sup.Status().StatusRev == before; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			l.t.Fatal("retry did nothing")
		}
	}
	return l.settled()
}

func (l *library) exit() {
	l.sup.Stop()
	<-l.sup.Finished()
}

// The database leaves before its journal, and both before the new one comes:
// no moment leaves a torn database without its journal.
func TestRecoverySetsTheDatabaseAsideFirst(t *testing.T) {
	all := recoverySteps(t)
	if slices.Index(all, "keep ohmytai.db") > slices.Index(all, "keep ohmytai.db-journal") ||
		slices.Index(all, "keep ohmytai.db-journal") > slices.Index(all, "place ohmytai.db") {
		t.Fatal(all)
	}
}

// However far a recovery's replacement gets before the files can no longer be
// moved, neither the retry button nor another start opens what is left: once
// the files are free, everything committed is there.
func TestRecoveryCutShortStaysStoppedUntilFinished(t *testing.T) {
	var all []string
	{
		dir := t.TempDir()
		count := &stuck{released: true}
		l := withSwapper(t, dir, setup{consented: true, before: func(d string) { tear(t, d) }}, swap.Swapper{Fault: count.fault})
		l.settled()
		// While it has a database open, tear() would not tear the next one.
		l.exit()
		all = count.seen()
	}
	stopped := 0
	for i, step := range all {
		t.Run(fmt.Sprint(i, " ", step), func(t *testing.T) {
			dir := t.TempDir()
			var committed string
			disk := &stuck{from: i}
			sw := swap.Swapper{Fault: disk.fault}
			l := withSwapper(t, dir, setup{consented: true, before: func(d string) { committed = tear(t, d) }}, sw)
			check := func(st supervisor.Status) {
				t.Helper()
				// Open only if the files are whole; else the database is not
				// touched, and none is made where it is missing.
				if st.Phase == supervisor.Recording {
					if got := dump(t, l.layout.DB); got != committed {
						t.Fatal("opened something else than what was committed", len(got), len(committed))
					}
				}
			}
			first := l.settled()
			check(first)
			st := l.retry()
			check(st)
			if st.Phase == supervisor.StorageError {
				stopped++
				if st.Code != "swap" {
					t.Fatal(st.Code)
				}
			}
			if st.Phase != supervisor.Recording {
				// Another start while it lasts.
				l.exit()
				l = withSwapper(t, dir, setup{}, sw)
				check(l.settled())
				check(l.retry())
			}
			disk.release()
			if l.sup.Status().Phase != supervisor.Recording {
				if st := l.retry(); st.Phase != supervisor.Recording {
					t.Fatal(st.Phase, st.Code)
				}
			}
			if got := dump(t, l.layout.DB); got != committed {
				t.Fatal(len(got), len(committed))
			}
			l.exit()
			if st := withSwapper(t, dir, setup{}, swap.Swapper{}).settled(); st.Phase != supervisor.Recording {
				t.Fatal(st.Phase, st.Code)
			}
			if got := dump(t, l.layout.DB); got != committed {
				t.Fatal(len(got), len(committed))
			}
		})
	}
	// Some of these leave a mix that cannot be finished yet.
	if stopped == 0 {
		t.Fatal("no case stayed stopped on an unfinished replacement")
	}
}

// damage writes over part of a page of the database, as a bad sector does.
func damage(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 3*4096 + 8; i < 3*4096+200; i++ {
		b[i] = 0xff
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// goodBackup holds rows of another library.
func goodBackup(t *testing.T) (path, held string) {
	t.Helper()
	l := paths.In(t.TempDir())
	record(t, l.DB, use("Chat", day.Add(time.Hour), time.Minute), use("Chat", day.Add(2*time.Hour), time.Minute))
	s := settings.Default()
	if _, err := (&settings.Store{Path: l.Settings, Categories: l.Categories}).Save(s); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "good"+backup.Extension)
	if _, err := backup.Write(t.Context(), path, backup.Files{Database: l.DB, Settings: l.Settings, Categories: l.Categories}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return path, dump(t, l.DB)
}

// damagedLibrary is a consented data directory with a database that no longer
// verifies. With a journal beside it, it cannot even be opened.
func damagedLibrary(t *testing.T, journal bool) func(dir string) {
	return func(dir string) {
		var events []activity.Event
		for i := range 2000 {
			events = append(events, use("Editor", day.Add(time.Duration(i)*20*time.Second), 10*time.Second))
		}
		db := paths.In(dir).DB
		record(t, db, events...)
		damage(t, db)
		if journal {
			if err := os.WriteFile(db+"-journal", []byte("left behind"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// original reports whether the damaged database, and its journal if it had
// one, are kept byte for byte.
func original(t *testing.T, dir string, database, journal string) bool {
	t.Helper()
	sets, _ := filepath.Glob(filepath.Join(paths.In(dir).Unreadable, "*"))
	return slices.ContainsFunc(sets, func(set string) bool {
		db := paths.In(set).DB
		return read(t, db) == database && read(t, db+"-journal") == journal
	})
}

// From the app: over data that cannot be read, whether it still opens or not,
// and however far the replacement gets before the files can no longer be
// moved. The retry button and another start stay stopped until it can finish,
// and the damaged originals are never lost.
func TestRestoreOverUnreadableDataThroughTheApp(t *testing.T) {
	good, held := goodBackup(t)
	for label, journal := range map[string]bool{"opens, no journal": false, "does not open, journal left": true} {
		start := func(t *testing.T, disk *stuck) (l *library, dir, database, left string) {
			dir = t.TempDir()
			sw := swap.Swapper{Fault: disk.fault}
			l = withSwapper(t, dir, setup{consented: true, before: damagedLibrary(t, journal)}, sw)
			l.jobs.Fault = disk.fault
			want := supervisor.Recording
			if journal {
				want = supervisor.RecoveryNeed
			}
			if st := l.settled(); st.Phase != want {
				t.Fatal(st.Phase, st.Code)
			}
			return l, dir, read(t, l.layout.DB), read(t, l.layout.DB+"-journal")
		}
		// ask restores, saying yes a second time: only then does the app know.
		ask := func(t *testing.T, l *library, disk *stuck, from int) dataops.Status {
			t.Helper()
			found := l.done("data.inspect", map[string]any{"path": good})
			if found.Unreadable {
				t.Fatal("told before looking")
			}
			st := l.job("data.restore", map[string]any{"token": found.Token})
			if st.State != dataops.Failed || st.Code != "current_damaged" || !st.Unreadable {
				t.Fatal(st)
			}
			l.settled()
			disk.arm(from)
			return l.job("data.restore", map[string]any{"token": found.Token})
		}
		var all []string
		stopped := 0
		t.Run(label, func(t *testing.T) {
			disk := &stuck{released: true}
			l, dir, database, left := start(t, disk)
			before := settingsOf(t, l)
			disk.released = true
			found := ask(t, l, disk, 1<<30)
			all = disk.seen()
			if found.State != dataops.Done {
				t.Fatal(found)
			}
			if st := l.settled(); st.Phase != supervisor.Recording {
				t.Fatal(st.Phase, st.Code)
			}
			if got := dump(t, l.layout.DB); got != held || !original(t, dir, database, left) {
				t.Fatal("not restored")
			}
			if after := settingsOf(t, l); after.Consent != before.Consent || after.Paused != before.Paused {
				t.Fatal(after)
			}
		})
		for i, step := range all {
			t.Run(fmt.Sprint(label, " stuck ", i, " ", step), func(t *testing.T) {
				disk := &stuck{released: true}
				l, dir, database, left := start(t, disk)
				st := ask(t, l, disk, i)
				// Whole old files, whole new ones, or stopped. Never open on a mix.
				check := func(now supervisor.Status) {
					t.Helper()
					switch {
					case now.Phase == supervisor.StorageError && now.Code == "swap":
					case read(t, l.layout.DB) == database && read(t, l.layout.DB+"-journal") == left:
					// Restored, and the look for a journal could not be had.
					case now.Code == "repair" && dump(t, l.layout.DB) == held && original(t, dir, database, left):
					case now.Phase == supervisor.Recording && dump(t, l.layout.DB) == held && original(t, dir, database, left):
					default:
						t.Fatal("a mix", now.Phase, now.Code, st)
					}
				}
				now := l.settled()
				check(now)
				if now.Phase == supervisor.StorageError && now.Code == "swap" {
					stopped++
					check(l.retry())
					l.exit()
					l = withSwapper(t, dir, setup{}, swap.Swapper{Fault: disk.fault})
					check(l.settled())
					check(l.retry())
				}
				disk.release()
				if now := l.sup.Status(); now.Phase == supervisor.StorageError || now.Code == "repair" {
					l.retry()
				}
				now = l.settled()
				if now.Code == "swap" || now.Code == "repair" {
					t.Fatal("still stopped", now.Code)
				}
				check(now)
				// Whichever files stayed, the settings with them are the same.
				if set := settingsOf(t, l); !set.Consent.Granted {
					t.Fatal("settings lost", set)
				}
				l.exit()
				l = withSwapper(t, dir, setup{}, swap.Swapper{})
				check(l.settled())
			})
		}
		if stopped == 0 {
			t.Fatal("no case stayed stopped on an unfinished replacement")
		}
	}
}

func settingsOf(t *testing.T, l *library) settings.Settings {
	t.Helper()
	r, err := (&settings.Store{Path: l.layout.Settings, Categories: l.layout.Categories}).Load()
	if err != nil {
		t.Fatal(err)
	}
	return r.Settings
}

// A database a later version wrote is neither recorded into nor replaced.
func TestNewerDataIsNotOfferedARestore(t *testing.T) {
	l := open(t, t.TempDir(), setup{consented: true, before: func(dir string) {
		db := paths.In(dir).DB
		record(t, db, use("Editor", day, time.Minute))
		b, err := os.ReadFile(db)
		if err != nil {
			t.Fatal(err)
		}
		b[63] = 9 // user_version
		if err := os.WriteFile(db, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}})
	st := l.waitPhase(supervisor.RecoveryNeed)
	if st.Code != "newer" || st.Restorable {
		t.Fatal(st.Code)
	}
	for _, m := range []string{"data.inspect", "data.restore"} {
		if _, e := l.page.call(t, m, map[string]any{}); e == nil || e.Code != ipc.CodeUnavailable {
			t.Fatal(m, e)
		}
	}
}
