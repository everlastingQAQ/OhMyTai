package dataops

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/correction"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/backup"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/recovery"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/swap"
)

// direct is a host with nothing recording: the job runs at once.
type direct struct{ before func() }

func (direct) Snapshot(context.Context, string) (settings.Settings, appnames.Doc, correction.List, error) {
	return settings.Settings{}, appnames.Doc{}, nil, errors.New("closed")
}
func (direct) DayIn(context.Context, string, lang.Lang) (dayview.Day, settings.Settings, error) {
	return dayview.Day{}, settings.Settings{}, errors.New("closed")
}
func (d *direct) Exclusive(job func(context.Context) error) error {
	if d.before != nil {
		d.before()
	}
	return job(context.Background())
}

// profile is a data directory holding rows rows.
func profile(t *testing.T, rows int) paths.Layout {
	t.Helper()
	l := paths.In(t.TempDir())
	st, err := activity.Open(l.DB, activity.Rules{Apps: map[string]activity.Rule{"Editor": {}}})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	var batch []activity.Event
	for i := range rows {
		s := at.Add(time.Duration(i) * time.Minute)
		batch = append(batch, activity.Event{Start: s, End: s.Add(time.Second), App: "Editor", State: activity.Active})
		if len(batch) == 500 || i == rows-1 {
			if err := st.Record(t.Context(), batch...); err != nil {
				t.Fatal(err)
			}
			batch = batch[:0]
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := (&settings.Store{Path: l.Settings, Categories: l.Categories}).Save(settings.Default()); err != nil {
		t.Fatal(err)
	}
	// A name of its own for each profile, so that whose names are there shows.
	if _, err := (&appnames.Store{Path: l.Names}).Save(appnames.New().Categorize([]string{fmt.Sprintf("old %d", rows)}, "Work")); err != nil {
		t.Fatal(err)
	}
	return l
}

func backupOf(t *testing.T, l paths.Layout) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "good"+backup.Extension)
	files := backup.Files{Database: l.DB, Settings: l.Settings, Categories: l.Categories, Names: l.Names, Look: l.Look}
	if _, err := backup.Write(t.Context(), path, files, time.Now()); err != nil {
		t.Fatal(err)
	}
	return path
}

// damage writes over part of a page, as a bad sector does.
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

func service(l paths.Layout, host Host) *Service {
	// Every reading is a minute on. Status reads it too, beside a running job.
	var minutes atomic.Int64
	start := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	return &Service{Layout: l, Host: host, Zone: func() *time.Location { return time.UTC },
		Now: func() time.Time { return start.Add(time.Duration(minutes.Add(1)) * time.Minute) }}
}

func wait(s *Service) Status {
	for {
		if st := s.Status(); st.State != Running {
			return st
		}
		time.Sleep(time.Millisecond)
	}
}

func inspect(t *testing.T, s *Service, path string) Status {
	t.Helper()
	s.Inspect(path)
	st := wait(s)
	if st.State != Done {
		t.Fatal(st)
	}
	return st
}

func restore(s *Service, token string) Status {
	s.Restore(token)
	return wait(s)
}

// files is what the data directory's own files hold; a missing one is absent.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	l := paths.In(dir)
	out := map[string]string{}
	for _, path := range []string{l.DB, l.DB + "-journal", l.DB + "-wal", l.DB + "-shm", l.Settings, l.Categories, l.Names, l.Corrections, l.Look} {
		b, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(path)] = string(b)
	}
	return out
}

func same(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func rows(t *testing.T, path string) int64 {
	t.Helper()
	sum, err := activity.Inspect(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return sum.Rows
}

// kept reports whether one of the folders of originals holds exactly want.
func kept(t *testing.T, l paths.Layout, want map[string]string) bool {
	t.Helper()
	sets, _ := filepath.Glob(filepath.Join(l.Unreadable, "*"))
	return slices.ContainsFunc(sets, func(set string) bool { return same(files(t, set), want) })
}

// Failed attempts, and restoring the same wrong file again, keep the automatic
// backup of the data that matters.
func TestAttemptsDoNotPruneTheGoodCopy(t *testing.T) {
	wrong := backupOf(t, profile(t, 1))
	l := profile(t, 200)
	host := &direct{}
	s := service(l, host)
	holding := func() (out []int64) {
		made, _ := filepath.Glob(filepath.Join(l.Backups, "auto-*"))
		for _, path := range made {
			m, err := backup.Extract(t.Context(), path, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, m.Rows)
		}
		return
	}
	if st := restore(s, inspect(t, s, wrong).Token); st.State != Done {
		t.Fatal(st)
	}
	// Failing after the safety backup, with the data unchanged.
	for range 4 {
		token := inspect(t, s, wrong).Token
		host.before = func() {
			os.WriteFile(filepath.Join(s.unpacked(), backup.Settings), []byte("x"), 0o600)
		}
		if st := restore(s, token); st.State != Failed || st.Code != "damaged" {
			t.Fatal(st)
		}
		host.before = nil
	}
	if got := holding(); !slices.Contains(got, 200) || len(got) != 2 {
		t.Fatal(got)
	}
	// And succeeding, with the same file.
	for range 4 {
		if st := restore(s, inspect(t, s, wrong).Token); st.State != Done {
			t.Fatal(st)
		}
	}
	if got := holding(); !slices.Contains(got, 200) {
		t.Fatal(got)
	}
}

// broken is a data directory whose database no longer verifies, with or
// without a journal beside it, and everything else there.
func broken(t *testing.T, journal bool) paths.Layout {
	t.Helper()
	l := profile(t, 2000)
	damage(t, l.DB)
	if journal {
		if err := os.WriteFile(l.DB+"-journal", []byte("left behind"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(l.Look, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return l
}

// The first answer says the data cannot be read and changes nothing; the same
// token then restores, once, keeping the files as they were.
func TestRestoreOverUnreadableData(t *testing.T) {
	good := backupOf(t, profile(t, 50))
	for label, journal := range map[string]bool{"without a journal": false, "with a journal": true} {
		t.Run(label, func(t *testing.T) {
			l := broken(t, journal)
			before := files(t, l.Dir)
			s := service(l, &direct{})
			found := inspect(t, s, good)
			if found.Unreadable {
				t.Fatal(found)
			}
			st := restore(s, found.Token)
			if st.State != Failed || st.Code != "current_damaged" || !st.Unreadable || st.Token != found.Token || st.From != found.From {
				t.Fatal(st)
			}
			if !same(files(t, l.Dir), before) {
				t.Fatal("changed")
			}
			if _, err := os.Lstat(l.Unreadable); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			if st := restore(s, st.Token); st.State != Done || !st.Aside {
				t.Fatal(st)
			}
			if rows(t, l.DB) != 50 {
				t.Fatal("not restored")
			}
			if _, ok := files(t, l.Dir)["ohmytai.db-journal"]; ok {
				t.Fatal("the old journal stayed")
			}
			if !kept(t, l, before) {
				t.Fatal("the originals are not kept")
			}
			// No automatic backup could be made, and none was dropped for it.
			if made, _ := filepath.Glob(filepath.Join(l.Backups, "*")); len(made) != 0 {
				t.Fatal(made)
			}
			if st := restore(s, found.Token); st.Code != "expired" {
				t.Fatal(st)
			}
		})
	}
}

// What is wrong with the current data is not said of the backup file, and what
// cannot be made safe is refused.
// The answer to the second question was yes, but by then the data reads: it
// is backed up as usual and nothing is set aside.
func TestRestoreAfterAllReadableSetsNothingAside(t *testing.T) {
	healthy, err := os.ReadFile(profile(t, 20).DB)
	if err != nil {
		t.Fatal(err)
	}
	l := broken(t, false)
	s := service(l, &direct{})
	st := restore(s, inspect(t, s, backupOf(t, profile(t, 50))).Token)
	if st.Code != "current_damaged" {
		t.Fatal(st)
	}
	if err := os.WriteFile(l.DB, healthy, 0o600); err != nil {
		t.Fatal(err)
	}
	if st := restore(s, st.Token); st.State != Done || st.Aside {
		t.Fatal(st)
	}
	if made, _ := filepath.Glob(filepath.Join(l.Backups, "*")); len(made) != 1 {
		t.Fatal(made)
	}
	if _, err := os.Lstat(l.Unreadable); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestRestoreNamesWhatIsWrong(t *testing.T) {
	good := backupOf(t, profile(t, 5))
	for code, spoil := range map[string]func(l paths.Layout){
		"current_newer": func(l paths.Layout) {
			b, _ := os.ReadFile(l.DB)
			b[63] = 9 // user_version
			os.WriteFile(l.DB, b, 0o600)
		},
		"current_settings": func(l paths.Layout) { os.WriteFile(l.Settings, []byte("{"), 0o600) },
	} {
		t.Run(code, func(t *testing.T) {
			l := profile(t, 20)
			spoil(l)
			before := files(t, l.Dir)
			s := service(l, &direct{})
			found := inspect(t, s, good)
			if st := restore(s, found.Token); st.State != Failed || st.Code != code {
				t.Fatal(st)
			}
			if !same(files(t, l.Dir), before) {
				t.Fatal("changed")
			}
		})
	}
	// A backup of data that cannot be read says so too.
	l := broken(t, false)
	s := service(l, &copying{dir: l})
	s.Backup(filepath.Join(t.TempDir(), "x"+backup.Extension))
	if st := wait(s); st.Code != "current_damaged" {
		t.Fatal(st)
	}
}

// copying hands out the database as it is for a snapshot.
type copying struct {
	direct
	dir paths.Layout
}

func (c *copying) Snapshot(_ context.Context, dst string) (settings.Settings, appnames.Doc, correction.List, error) {
	b, err := os.ReadFile(c.dir.DB)
	if err == nil {
		err = os.WriteFile(dst, b, 0o600)
	}
	return settings.Default(), appnames.Doc{}, nil, err
}

// A held file or a full disk is not damage: nothing is set aside for it.
func TestUnopenableDataIsNotSetAside(t *testing.T) {
	good := backupOf(t, profile(t, 5))
	l := broken(t, false)
	if err := os.Chmod(l.DB, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(l.DB, 0o600) })
	if f, err := os.Open(l.DB); err == nil {
		f.Close()
		t.Skip("this user reads every file")
	}
	s := service(l, &direct{})
	found := inspect(t, s, good)
	st := restore(s, found.Token)
	if found.Unreadable || st.State != Failed || st.Code == "current_damaged" {
		t.Fatal(found, st)
	}
	if _, err := os.Lstat(l.Unreadable); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

// A dismissed question keeps nothing ready.
func TestDiscard(t *testing.T) {
	l := profile(t, 5)
	s := service(l, &direct{})
	token := inspect(t, s, backupOf(t, profile(t, 2))).Token
	s.Discard("another")
	if _, err := os.Lstat(s.unpacked()); err != nil {
		t.Fatal(err)
	}
	if st := s.Discard(token); st.Token != "" {
		t.Fatal(st)
	}
	if _, err := os.Lstat(s.unpacked()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("still unpacked", err)
	}
	if st := restore(s, token); st.Code != "expired" || rows(t, l.DB) != 5 {
		t.Fatal(st)
	}
}

type killed struct{}

// die runs f, stopping it dead at the nth step as a crash would, and reports
// whether there were that many.
func die(fault *func(string) error, n int, f func()) (died bool) {
	count := 0
	*fault = func(string) error {
		if count == n {
			panic(killed{})
		}
		count++
		return nil
	}
	defer func() {
		*fault = nil
		if r := recover(); r != nil {
			if _, ok := r.(killed); !ok {
				panic(r)
			}
			died = true
		}
	}()
	f()
	return false
}

// prepared is a broken directory with the backup unpacked, ready for replace.
func prepared(t *testing.T, journal bool, good string) (paths.Layout, *Service, map[string]string) {
	t.Helper()
	l := broken(t, journal)
	before := files(t, l.Dir)
	s := service(l, &direct{})
	if err := fresh(s.unpacked()); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.Extract(t.Context(), good, s.unpacked()); err != nil {
		t.Fatal(err)
	}
	return l, s, before
}

// whole checks that the directory holds all the old files or all the new ones,
// and in the latter case that the old ones are kept.
func whole(t *testing.T, l paths.Layout, before map[string]string) (restored bool) {
	t.Helper()
	after := files(t, l.Dir)
	if same(after, before) {
		return false
	}
	if _, ok := after["ohmytai.db-journal"]; ok || rows(t, l.DB) != 50 {
		t.Fatal("a mix of old and new", len(after), ok)
	}
	if !strings.Contains(after["names.json"], `"old 50"`) {
		t.Fatal("the database of the backup, the names of before", after["names.json"])
	}
	if !kept(t, l, before) {
		t.Fatal("the originals are gone")
	}
	return true
}

// workers bounds the subtests that run side by side. Half of the processors are
// left to the tests of other packages, some of which watch the clock.
var workers = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))

// beside lets a subtest run side by side with others, a bounded number at once.
// It is for one that shares nothing it writes: the step tests below each have
// data directories of their own, and only read the backup they restore.
func beside(t *testing.T) {
	t.Helper()
	t.Parallel()
	workers <- struct{}{}
	t.Cleanup(func() { <-workers })
}

// Restoring over data that cannot be read, a failure or a kill at any step,
// and another while the next start finishes, leaves one whole set, with the
// originals safe either way.
func TestEveryStepOfRestoringOverUnreadableData(t *testing.T) {
	good := backupOf(t, profile(t, 50))
	for label, journal := range map[string]bool{"without a journal": false, "with a journal": true} {
		var all []string
		{
			_, s, _ := prepared(t, journal, good)
			s.Fault = func(step string) error { all = append(all, step); return nil }
			if err := s.replace(t.Context(), true); err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Contains(all, "aside ohmytai.db") || journal && slices.Index(all, "keep ohmytai.db-journal") > slices.Index(all, "place ohmytai.db") {
			t.Fatal(all)
		}
		for i, step := range all {
			t.Run(fmt.Sprint(label, " fail ", i, " ", step), func(t *testing.T) {
				beside(t)
				l, s, before := prepared(t, journal, good)
				n := 0
				s.Fault = func(string) error {
					if n++; n-1 == i {
						return errors.New("no")
					}
					return nil
				}
				err := s.replace(t.Context(), true)
				if errors.Is(err, swap.ErrUnfinished) {
					t.Fatal(err)
				}
				if err := (swap.Swapper{Dir: l.Dir}).Resume(); err != nil {
					t.Fatal(err)
				}
				if whole(t, l, before) != (err == nil) {
					t.Fatal(err)
				}
			})
			t.Run(fmt.Sprint(label, " kill ", i, " ", step), func(t *testing.T) {
				beside(t)
				for second := 0; ; second++ {
					l, s, before := prepared(t, journal, good)
					if !die(&s.Fault, i, func() { _ = s.replace(t.Context(), true) }) {
						t.Fatal("not killed")
					}
					next := swap.Swapper{Dir: l.Dir}
					again := die(&next.Fault, second, func() { _ = next.Resume() })
					if err := next.Resume(); err != nil {
						t.Fatal(err)
					}
					whole(t, l, before)
					if !again {
						return
					}
				}
			})
		}
	}
}

// Wherever a restore is killed, a settings file is there only beside the whole
// of the old data or of the new: a build that knows nothing of the unfinished
// replacement finds none, and waits to be agreed to.
func TestKilledRestoreLeavesNoSettingsBesideAMix(t *testing.T) {
	good := backupOf(t, profile(t, 50))
	runs := 0
	for i := 0; ; i++ {
		l := profile(t, 200)
		s := service(l, &direct{})
		if err := fresh(s.unpacked()); err != nil {
			t.Fatal(err)
		}
		if _, err := backup.Extract(t.Context(), good, s.unpacked()); err != nil {
			t.Fatal(err)
		}
		if !die(&s.Fault, i, func() { _ = s.replace(t.Context(), false) }) {
			break
		}
		if _, err := os.Lstat(l.Settings); err == nil {
			if _, err := os.Lstat(l.DB); err != nil {
				t.Fatal("settings, and no database, at", i)
			}
			n := rows(t, l.DB)
			if n != 200 && n != 50 {
				t.Fatal(n, "rows at", i)
			}
			if b, err := os.ReadFile(l.Names); err != nil || !strings.Contains(string(b), fmt.Sprintf(`"old %d"`, n)) {
				t.Fatal("names of another data set at", i, string(b), err)
			}
		}
		runs++
	}
	if runs < 8 {
		t.Fatal(runs)
	}
}

// The backup's time is said on the clock the dates are.
func TestBackupTimeIsInTheDataZone(t *testing.T) {
	s := service(profile(t, 1), &direct{})
	s.Zone = func() *time.Location { return time.FixedZone("there", 8*3600) }
	found := inspect(t, s, backupOf(t, profile(t, 1)))
	at, err := time.Parse(time.RFC3339, found.Created)
	if err != nil || !strings.HasSuffix(found.Created, "+08:00") || time.Since(at).Abs() > time.Hour {
		t.Fatal(found.Created, err)
	}
}

// busy is a host whose snapshot waits to be let go.
type busy struct {
	direct
	began, finish chan struct{}
}

func (b *busy) Snapshot(context.Context, string) (settings.Settings, appnames.Doc, correction.List, error) {
	close(b.began)
	<-b.finish
	return settings.Settings{}, appnames.Doc{}, nil, errors.New("closed")
}

// Putting a backup away, by hand or by time, while another job runs takes
// effect when that job ends.
func TestDiscardDuringAnotherJob(t *testing.T) {
	l := profile(t, 1)
	host := &busy{began: make(chan struct{}), finish: make(chan struct{})}
	s := service(l, host)
	token := inspect(t, s, backupOf(t, profile(t, 1))).Token
	s.Backup(filepath.Join(t.TempDir(), "other"+backup.Extension))
	<-host.began
	s.Discard(token) // what the timer does
	close(host.finish)
	wait(s)
	if _, err := os.Lstat(s.unpacked()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("still unpacked", err)
	}
	if st := restore(s, token); st.Code != "expired" {
		t.Fatal(st)
	}
}

// killedBeforeDone restores 300 rows over 20 and dies with every file of the
// backup in its place and that not yet noted.
func killedBeforeDone(t *testing.T) paths.Layout {
	t.Helper()
	good := backupOf(t, profile(t, 300))
	l := profile(t, 20)
	s := service(l, &direct{})
	s.Fault = func(step string) error {
		if step == "plan done" {
			panic(step)
		}
		return nil
	}
	if err := fresh(s.unpacked()); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.Extract(t.Context(), good, s.unpacked()); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("not killed")
			}
		}()
		_ = s.replace(t.Context(), false)
	}()
	return l
}

// A build that knows nothing of swap\ records into the restored database and is
// killed in the middle of a commit: the journal is that database's own.
func TestLaterJournalOfTheRestoredDataStays(t *testing.T) {
	l := killedBeforeDone(t)
	committed, err := os.ReadFile(l.DB)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", l.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	if _, err := raw.Exec(`PRAGMA cache_size=1; BEGIN; WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<2000)
		INSERT INTO spans(start_s,end_s,kind,stop_reason,app,domain,category) SELECT 1800000000+i*60, 1800000000+i*60+1, 1, 0, 'Editor', '', '' FROM n`); err != nil {
		t.Fatal(err)
	}
	torn := map[string][]byte{}
	for _, path := range []string{l.DB, l.DB + "-journal"} {
		if torn[path], err = os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
	}
	if bytes.Equal(torn[l.DB], committed) {
		t.Fatal("nothing of the commit reached the database")
	}
	if _, err := raw.Exec("ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	for path, b := range torn {
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sw := swap.Swapper{Dir: l.Dir}
	if err := sw.Resume(); err != nil {
		t.Fatal(err)
	}
	if _, err := recovery.Run(t.Context(), sw, filepath.Base(l.DB), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := rows(t, l.DB); got != 300 {
		t.Fatal("rows", got)
	}
}

// The same build saves a category where the backup brought no category file.
func TestLaterCategoryFileStays(t *testing.T) {
	l := killedBeforeDone(t)
	if _, err := os.Lstat(l.Categories); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("the backup was to bring none", err)
	}
	if err := os.WriteFile(l.Categories, []byte("made since"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (swap.Swapper{Dir: l.Dir}).Resume(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(l.Categories); err != nil || string(b) != "made since" {
		t.Fatal(string(b), err)
	}
}
