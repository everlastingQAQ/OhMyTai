package hostapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/desktop/internal/backup"
	"ohmytai/desktop/internal/dataops"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/recovery"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/swap"
)

// inBackups reports whether an automatic backup the app can restore holds
// exactly the rows committed.
func inBackups(t *testing.T, dir, committed string) bool {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(paths.In(dir).Backups, "*"+backup.Extension))
	return slices.ContainsFunc(found, func(path string) bool {
		to := t.TempDir()
		if _, err := backup.Extract(t.Context(), path, to); err != nil {
			t.Fatal(err)
		}
		return dump(t, filepath.Join(to, backup.Database)) == committed
	})
}

// setAside is how many sets of unreadable data there are.
func setAside(dir string) int {
	sets, _ := os.ReadDir(paths.In(dir).Unreadable)
	return len(sets)
}

// failAt fails one step, the one at the given count, and no other.
func failAt(at int) swap.Swapper {
	var n atomic.Int64
	return swap.Swapper{Fault: func(string) error {
		if n.Add(1)-1 == int64(at) {
			return errors.New("no room, or held")
		}
		return nil
	}}
}

// recoverySteps is every step a start takes to bring back an interrupted
// database.
func recoverySteps(t *testing.T) []string {
	t.Helper()
	count := &stuck{released: true}
	l := withSwapper(t, t.TempDir(), setup{consented: true, before: func(d string) { tear(t, d) }}, swap.Swapper{Fault: count.fault})
	l.settled()
	l.exit()
	steps := count.seen()
	for _, want := range []string{"look ohmytai.db", "new set", "stage", "roll back", "keep ohmytai.db", "place ohmytai.db"} {
		if !slices.Contains(steps, want) {
			t.Fatal(want, steps)
		}
	}
	return steps
}

// stopped fails unless what stopped the app, if anything did, is something
// that trying again can mend. It never calls the data unreadable.
func stopped(t *testing.T, st supervisor.Status) bool {
	t.Helper()
	switch {
	case st.Phase == supervisor.Recording:
		return false
	case st.Phase == supervisor.RecoveryNeed && st.Code == "repair":
	case st.Phase == supervisor.StorageError && st.Code == "swap":
	default:
		t.Fatal("told", st.Phase, st.Code)
	}
	return true
}

// restoreOver restores good, which must succeed the first time: nothing was
// ever wrong with the data that was there.
func restoreOver(t *testing.T, l *library, good, held, committed string) {
	t.Helper()
	found := l.done("data.inspect", map[string]any{"path": good})
	if found.Unreadable {
		t.Fatal("told unreadable")
	}
	l.done("data.restore", map[string]any{"token": found.Token})
	if st := l.settled(); st.Phase != supervisor.Recording && st.Phase != supervisor.Paused {
		t.Fatal(st.Phase, st.Code)
	}
	if dump(t, l.layout.DB) != held || !inBackups(t, l.layout.Dir, committed) || setAside(l.layout.Dir) != 0 {
		t.Fatal("restored without the earlier data in a backup", setAside(l.layout.Dir))
	}
}

// Recovery fails at each of its steps for a reason that is not in the files.
// The retry button and a restore then keep every committed row: live, or in a
// backup the app can restore.
func TestRecoveryThatCannotRunLosesNothing(t *testing.T) {
	good, held := goodBackup(t)
	for i, step := range recoverySteps(t) {
		start := func(t *testing.T, sw swap.Swapper) (*library, string, supervisor.Status) {
			var committed string
			l := withSwapper(t, t.TempDir(), setup{consented: true, before: func(d string) { committed = tear(t, d) }}, sw)
			return l, committed, l.settled()
		}
		t.Run(fmt.Sprint(i, " ", step, ", then 重试"), func(t *testing.T) {
			l, committed, st := start(t, failAt(i))
			if stopped(t, st) {
				if st := l.retry(); st.Phase != supervisor.Recording {
					t.Fatal(st.Phase, st.Code)
				}
			}
			if dump(t, l.layout.DB) != committed {
				t.Fatal("rows lost")
			}
		})
		t.Run(fmt.Sprint(i, " ", step, ", then 从备份恢复"), func(t *testing.T) {
			l, committed, st := start(t, failAt(i))
			if stopped(t, st) && st.Code == "swap" {
				// Nothing may be replaced over a mix: finish it first.
				l.retry()
			}
			restoreOver(t, l, good, held, committed)
		})
		t.Run(fmt.Sprint(i, " ", step, ", while it lasts"), func(t *testing.T) {
			disk := &stuck{from: i}
			l, committed, st := start(t, swap.Swapper{Fault: disk.fault})
			l.jobs.Fault = disk.fault
			restored := false
			if stopped(t, st) && st.Code == "repair" {
				found := l.done("data.inspect", map[string]any{"path": good})
				r := l.job("data.restore", map[string]any{"token": found.Token})
				if r.Unreadable || r.Code == "current_damaged" {
					t.Fatal("called unreadable", r)
				}
				restored = r.State == dataops.Done
				st = l.settled()
				stopped(t, st)
			}
			if setAside(l.layout.Dir) != 0 {
				t.Fatal("set aside")
			}
			disk.release()
			if st.Phase != supervisor.Recording {
				if st = l.retry(); st.Phase != supervisor.Recording {
					t.Fatal(st.Phase, st.Code)
				}
			}
			got := dump(t, l.layout.DB)
			if !restored && got != committed || restored && (got != held || !inBackups(t, l.layout.Dir, committed)) {
				t.Fatal("rows lost", restored)
			}
		})
		// Without consent nothing has opened the data: the restore is the first
		// to meet the journal, and fails at the same step.
		t.Run(fmt.Sprint(i, " ", step, ", before any recovery has run"), func(t *testing.T) {
			var committed string
			dir := t.TempDir()
			l := withSwapper(t, dir, setup{before: func(d string) {
				committed = tear(t, d)
				if _, err := (&settings.Store{Path: paths.In(d).Settings, Categories: paths.In(d).Categories}).Save(settings.Default()); err != nil {
					t.Fatal(err)
				}
			}}, swap.Swapper{})
			l.waitPhase(supervisor.ConsentNeeded)
			l.jobs.Fault = failAt(i).Fault
			found := l.done("data.inspect", map[string]any{"path": good})
			r := l.job("data.restore", map[string]any{"token": found.Token})
			if r.Unreadable || r.Code == "current_damaged" || setAside(dir) != 0 {
				t.Fatal("called unreadable", r)
			}
			l.waitPhase(supervisor.ConsentNeeded)
			if r.State != dataops.Done {
				found = l.done("data.inspect", map[string]any{"path": good})
				l.done("data.restore", map[string]any{"token": found.Token})
			}
			// A restore that got as far as replacing and was run again has the
			// earlier data in the older of its two backups.
			if dump(t, l.layout.DB) != held || !inBackups(t, dir, committed) {
				t.Fatal("rows lost")
			}
		})
	}
}

// The system's own refusals, with no step made to fail.
func TestRecoveryRefusedByTheSystem(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs file permissions")
	}
	good, held := goodBackup(t)
	for name, c := range map[string]struct{ refuse, allow func(dir string) error }{
		"the database may not be read": {
			func(d string) error { return os.Chmod(paths.In(d).DB, 0) },
			func(d string) error { return os.Chmod(paths.In(d).DB, 0o600) },
		},
		"the originals cannot be set aside": {
			func(d string) error { return os.WriteFile(filepath.Join(d, "recovery"), nil, 0o600) },
			func(d string) error { return os.Remove(filepath.Join(d, "recovery")) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			var committed string
			dir := t.TempDir()
			l := withSwapper(t, dir, setup{consented: true, before: func(d string) {
				committed = tear(t, d)
				if err := c.refuse(d); err != nil {
					t.Fatal(err)
				}
			}}, swap.Swapper{})
			if st := l.settled(); st.Phase != supervisor.RecoveryNeed || st.Code != "repair" || !st.Restorable {
				t.Fatal(st.Phase, st.Code, st.Restorable)
			}
			found := l.done("data.inspect", map[string]any{"path": good})
			if r := l.job("data.restore", map[string]any{"token": found.Token}); r.State != dataops.Failed || r.Unreadable || r.Code == "current_damaged" {
				t.Fatal(r)
			}
			l.settled()
			if setAside(dir) != 0 {
				t.Fatal("set aside")
			}
			if err := c.allow(dir); err != nil {
				t.Fatal(err)
			}
			if st := l.retry(); st.Phase != supervisor.Recording || dump(t, l.layout.DB) != committed {
				t.Fatal(st.Phase, st.Code)
			}
			restoreOver(t, l, good, held, committed)
		})
	}
}

// Damage that recovery meets is still damage: the page says so, 重试 stays
// stopped, and a restore keeps the files as they were before it replaces them.
func TestRecoveryThatMeetsDamage(t *testing.T) {
	good, held := goodBackup(t)
	write := func(t *testing.T, path string, b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(change func([]byte)) func(t *testing.T, db string) {
		return func(t *testing.T, db string) {
			record(t, db, use("Editor", day, time.Minute))
			b := []byte(read(t, db))
			change(b)
			write(t, db, b)
		}
	}
	for name, spoil := range map[string]func(t *testing.T, db string){
		"a page":     func(t *testing.T, db string) { damagedLibrary(t, false)(filepath.Dir(db)) },
		"the schema": edit(func(b []byte) { copy(b[100:700], make([]byte, 600)) }),
		"the header": edit(func(b []byte) { b[68] ^= 1 }),
		"the rows": func(t *testing.T, db string) {
			record(t, db, use("Editor", day, time.Minute))
			raw, err := sql.Open("sqlite", db)
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			if _, err := raw.Exec("INSERT INTO spans SELECT start_s+1, end_s+1, kind, app, domain, category, stop_reason FROM spans"); err != nil {
				t.Fatal(err)
			}
		},
		"a log beside it": func(t *testing.T, db string) {
			record(t, db, use("Editor", day, time.Minute))
			write(t, db+"-wal", []byte("left behind"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			l := withSwapper(t, dir, setup{consented: true, before: func(d string) {
				spoil(t, paths.In(d).DB)
				write(t, paths.In(d).DB+"-journal", []byte("left behind"))
			}}, swap.Swapper{})
			check := func(st supervisor.Status) {
				t.Helper()
				if st.Phase != supervisor.RecoveryNeed || st.Code != "recovery_needed" {
					t.Fatal(st.Phase, st.Code)
				}
			}
			check(l.settled())
			check(l.retry())
			database, journal := read(t, l.layout.DB), read(t, l.layout.DB+"-journal")
			found := l.done("data.inspect", map[string]any{"path": good})
			if r := l.job("data.restore", map[string]any{"token": found.Token}); r.Code != "current_damaged" || setAside(dir) != 0 {
				t.Fatal(r)
			}
			check(l.settled())
			l.done("data.restore", map[string]any{"token": found.Token})
			if st := l.settled(); st.Phase != supervisor.Recording || dump(t, l.layout.DB) != held || !original(t, dir, database, journal) {
				t.Fatal(st.Phase, st.Code)
			}
		})
	}
}

// The last write of a session failed and left its journal: the restore meets
// it between closing the database and replacing it.
func TestRestoreAfterALastWriteThatFailed(t *testing.T) {
	good, held := goodBackup(t)
	for name, fails := range map[string]bool{"recovered": false, "recovery cannot run": true} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			disk := &stuck{released: true}
			sw := swap.Swapper{Dir: dir, Fault: disk.fault}
			var tearNext atomic.Bool
			var committed string
			l := openWith(t, dir, setup{consented: true}, func(d *supervisor.Deps) {
				d.Resume = func() error {
					if tearNext.CompareAndSwap(true, false) {
						committed = tear(t, dir)
					}
					return sw.Resume()
				}
				d.Recover = func(ctx context.Context) (bool, error) {
					return recovery.Run(ctx, sw, "ohmytai.db", time.Now())
				}
			})
			l.waitPhase(supervisor.Recording)
			found := l.done("data.inspect", map[string]any{"path": good})
			if fails {
				disk.arm(0)
				l.jobs.Fault = disk.fault
			}
			tearNext.Store(true)
			r := l.job("data.restore", map[string]any{"token": found.Token})
			st := l.settled()
			if r.Unreadable || r.Code == "current_damaged" || setAside(dir) != 0 {
				t.Fatal("called unreadable", r)
			}
			if !fails {
				if r.State != dataops.Done || dump(t, l.layout.DB) != held || !inBackups(t, dir, committed) {
					t.Fatal(r)
				}
				return
			}
			if r.State != dataops.Failed || !stopped(t, st) {
				t.Fatal(r, st.Phase)
			}
			disk.release()
			if st := l.retry(); st.Phase != supervisor.Recording || dump(t, l.layout.DB) != committed {
				t.Fatal(st.Phase, st.Code)
			}
		})
	}
}

// SQLite ignores an empty journal; so does a restore.
func TestEmptyLeftoverJournalIsNotDamage(t *testing.T) {
	good, held := goodBackup(t)
	dir := t.TempDir()
	var committed string
	l := withSwapper(t, dir, setup{before: func(d string) {
		db := paths.In(d).DB
		record(t, db, use("Editor", day, time.Minute))
		committed = dump(t, db)
		if _, err := (&settings.Store{Path: paths.In(d).Settings, Categories: paths.In(d).Categories}).Save(settings.Default()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(db+"-journal", nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}}, swap.Swapper{})
	l.waitPhase(supervisor.ConsentNeeded)
	found := l.done("data.inspect", map[string]any{"path": good})
	if found.Unreadable {
		t.Fatal("told unreadable")
	}
	l.done("data.restore", map[string]any{"token": found.Token})
	if dump(t, l.layout.DB) != held || !inBackups(t, dir, committed) || setAside(dir) != 0 {
		t.Fatal("not restored over a backed up database")
	}
	if _, err := os.Lstat(l.layout.DB + "-journal"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}
