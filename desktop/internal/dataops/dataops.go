// Package dataops runs the user's data jobs one at a time: backup, restore and
// CSV export. It composes the packages that know the formats and reaches the
// running program only through Host; it knows nothing of the window, the tray
// or how recording is run. It logs and reports codes, never paths.
package dataops

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/correction"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/backup"
	"ohmytai/desktop/internal/correctionfile"
	"ohmytai/desktop/internal/csvexport"
	"ohmytai/desktop/internal/keep"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/outfile"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/recovery"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/swap"
)

// Host is what the jobs need of the running program.
type Host interface {
	// Snapshot writes a consistent copy of the database to dst and returns the
	// settings, names and corrections in force.
	Snapshot(ctx context.Context, dst string) (settings.Settings, appnames.Doc, correction.List, error)
	// DayIn reads one day as the statistics views show it, with what is made up
	// for app names in l.
	DayIn(ctx context.Context, date string, l lang.Lang) (dayview.Day, settings.Settings, error)
	// Exclusive runs job while nothing records and no database is open, then
	// goes on from what the files say.
	Exclusive(job func(ctx context.Context) error) error
}

// Operations and states.
const (
	OpBackup  = "backup"
	OpExport  = "export"
	OpInspect = "inspect"
	OpRestore = "restore"

	Idle    = "idle"
	Running = "running"
	Done    = "done"
	Failed  = "failed"
)

// Status is the current or last job. It holds no paths and no names.
type Status struct {
	Job   uint64 `json:"job"` // grows with each job accepted
	Op    string `json:"op,omitempty"`
	State string `json:"state"`
	Code  string `json:"code,omitempty"` // why it failed
	Done  int    `json:"done,omitempty"` // days exported of Total
	Total int    `json:"total,omitempty"`
	// What an inspected backup holds, and what restores it. From and To are
	// empty when it holds no recorded time.
	Token   string `json:"token,omitempty"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Created string `json:"created,omitempty"`
	// Zone names the time zone the dates and times are in.
	Zone string `json:"zone,omitempty"`
	// Unreadable says that restoring this backup puts the current data aside
	// as it is, since it cannot be read and so cannot be backed up.
	Unreadable bool `json:"unreadable,omitempty"`
	// Aside says that this restore did keep the current files that way.
	Aside bool `json:"aside,omitempty"`
}

// keptFor is how long an inspected backup stays ready to be restored.
const keptFor = 10 * time.Minute

// Service runs the jobs.
type Service struct {
	Layout paths.Layout
	Host   Host
	Zone   func() *time.Location
	Now    func() time.Time
	// Language is the one in force, for the words of an export; nil: Chinese.
	Language func() lang.Lang
	// After is told when a job has ended and left memory to give back.
	After func()
	Logf  func(format string, args ...any)
	// Fault, when set, runs before each step of a restore that changes the
	// disk. Tests only.
	Fault func(step string) error

	mu      sync.Mutex
	st      Status
	staged  Status // the unpacked backup that may be restored: token, range, date
	expired bool   // it was to go while a job ran
	expiry  *time.Timer
	closed  bool
	cleaned bool
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// Work directories in the data directory, so they are as private as it is.
func (s *Service) transfer() string { return filepath.Join(s.Layout.Dir, "transfer") }
func (s *Service) unpacked() string { return filepath.Join(s.transfer(), "restore") }

// Status reports the current or last job.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	if st.State == "" {
		st.State = Idle
	}
	if s.Zone != nil && s.Now != nil {
		loc := s.Zone()
		_, offset := s.Now().In(loc).Zone()
		st.Zone = csvexport.ZoneText(loc.String(), offset)
	}
	return st
}

// start runs one job unless one is running; the status says which happened.
func (s *Service) start(op string, job func(ctx context.Context, st *Status) error) (Status, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.st.State == Running {
		return s.st, false
	}
	if s.ctx == nil {
		s.ctx, s.cancel = context.WithCancel(context.Background())
	}
	s.st = Status{Job: s.st.Job + 1, Op: op, State: Running}
	s.wg.Add(1)
	ctx := s.ctx
	go func() {
		defer s.wg.Done()
		var result Status
		err := job(ctx, &result)
		s.mu.Lock()
		s.st.Token, s.st.From, s.st.To, s.st.Created, s.st.Unreadable = result.Token, result.From, result.To, result.Created, result.Unreadable
		if err == nil {
			s.st.State = Done
		} else {
			s.st.State, s.st.Code = Failed, code(err)
		}
		if s.expired {
			s.drop()
		}
		st := s.st
		s.mu.Unlock()
		if s.Logf != nil {
			s.Logf("data op=%s state=%s code=%s", st.Op, st.State, st.Code)
		}
		if s.After != nil {
			s.After()
		}
	}()
	return s.st, true
}

// Clean removes what an earlier run left in the work directories, such as an
// unpacked backup that was never restored. It is for the one process that
// holds the data directory, once it does: only the first call, and only
// before any job, does anything.
func (s *Service) Clean() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cleaned || s.st.Job != 0 {
		return
	}
	s.cleaned = true
	_ = os.RemoveAll(s.transfer())
}

// Close cancels the running job and waits for it.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.hold(Status{})
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

type coded string

func (c coded) Error() string { return "dataops: " + string(c) }
func (c coded) Code() string  { return string(c) }

// ErrTarget: the program's own directory is no place for the user's files.
var ErrTarget error = coded("inside")

// What a restore says about the current data; the codes without "current_"
// are about the backup file.
const (
	// It cannot be read. Nothing was changed: restoring again puts it aside.
	errCurrentDamaged  = coded("current_damaged")
	errCurrentNewer    = coded("current_newer")    // a later version wrote it
	errCurrentSettings = coded("current_settings") // the settings cannot be read
	errCurrentUnsaved  = coded("current_unsaved")  // no backup of it could be made
)

func code(err error) string {
	var c interface{ Code() string }
	switch {
	case errors.Is(err, backup.ErrForeign):
		return "foreign"
	case errors.Is(err, backup.ErrDamaged):
		return "damaged"
	case errors.Is(err, backup.ErrNewer):
		return "newer"
	case errors.Is(err, backup.ErrTooLarge):
		return "too_large"
	case errors.Is(err, swap.ErrUnfinished):
		return "unfinished"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &c):
		return c.Code()
	case outfile.Full(err):
		return "disk_full"
	case outfile.Locked(err):
		return "locked"
	case errors.Is(err, fs.ErrNotExist):
		return "missing"
	case errors.Is(err, activity.ErrFull):
		return "disk_full"
	}
	return "io"
}

// target accepts a place for one of the user's files: absolute, and outside
// the data directory.
func (s *Service) target(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return coded("bad_path")
	}
	resolve := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		return strings.ToLower(p) // Windows takes either case for one place
	}
	dir := resolve(s.Layout.Dir)
	for p := resolve(filepath.Dir(path)); ; {
		if p == dir {
			return ErrTarget
		}
		up := filepath.Dir(p)
		if up == p {
			return nil
		}
		p = up
	}
}

// files are the live files of the data directory.
func (s *Service) files() backup.Files {
	return backup.Files{Database: s.Layout.DB, Settings: s.Layout.Settings, Categories: s.Layout.Categories, Names: s.Layout.Names, Corrections: s.Layout.Corrections,
		Look: s.Layout.Look, Sites: s.Layout.Sites}
}

// fresh empties a work directory.
func fresh(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o700)
}

// Backup writes everything to one file at target.
func (s *Service) Backup(target string) (Status, bool) {
	return s.start(OpBackup, func(ctx context.Context, _ *Status) error {
		if err := s.target(target); err != nil {
			return err
		}
		work := filepath.Join(s.transfer(), "backup")
		if err := fresh(work); err != nil {
			return err
		}
		defer os.RemoveAll(work)
		src := backup.Files{Database: filepath.Join(work, backup.Database), Settings: filepath.Join(work, backup.Settings),
			Categories: filepath.Join(work, backup.Categories), Look: s.Layout.Look, Sites: s.Layout.Sites}
		// The database first: the settings then know every app in it.
		set, names, corrections, err := s.Host.Snapshot(ctx, src.Database)
		if err != nil {
			return err
		}
		if !names.Empty() {
			b, err := names.Encode()
			if err != nil {
				return err
			}
			src.Names = filepath.Join(work, backup.Names)
			if err := settings.WriteAtomic(src.Names, b); err != nil {
				return err
			}
		}
		if len(corrections) > 0 {
			src.Corrections = filepath.Join(work, backup.Corrections)
			if err := (&correctionfile.Store{Path: src.Corrections}).Save(corrections); err != nil {
				return err
			}
		}
		if _, err := (&settings.Store{Path: src.Settings, Categories: src.Categories}).Save(set); err != nil {
			return err
		}
		_, err = backup.Write(ctx, target, src, s.Now())
		if errors.Is(err, backup.ErrDamaged) {
			return errCurrentDamaged // of the data, not of a backup file
		}
		return err
	})
}

// Export writes the days asked for as CSV at target.
func (s *Service) Export(target string, r csvexport.Request) (Status, bool) {
	return s.start(OpExport, func(ctx context.Context, _ *Status) error {
		if err := s.target(target); err != nil {
			return err
		}
		if _, err := r.Dates(); err != nil {
			return coded("bad_request")
		}
		r.Zone = s.Zone().String()
		if s.Language != nil {
			r.Language = s.Language()
		}
		return csvexport.Write(ctx, target, r, s.days(r.Language), func(done, total int) {
			s.mu.Lock()
			s.st.Done, s.st.Total = done, total
			s.mu.Unlock()
		})
	})
}

// days reads the days to export, in the words of l.
func (s *Service) days(l lang.Lang) csvexport.Source {
	return func(ctx context.Context, date string) (csvexport.Day, error) { return s.day(ctx, date, l) }
}

// day reads one day, waiting out reads and settings changes going on beside.
func (s *Service) day(ctx context.Context, date string, l lang.Lang) (csvexport.Day, error) {
	for try := 0; ; try++ {
		d, set, err := s.Host.DayIn(ctx, date, l)
		if err == nil {
			return csvexport.FromView(d, csvexport.Categories(set, l), l), nil
		}
		if try == 50 {
			return csvexport.Day{}, err
		}
		select {
		case <-ctx.Done():
			return csvexport.Day{}, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Inspect unpacks and checks a backup. Nothing live is touched; the status
// says what it holds and gives the token that restores it.
func (s *Service) Inspect(path string) (Status, bool) {
	return s.start(OpInspect, func(ctx context.Context, out *Status) error {
		s.mu.Lock()
		s.hold(Status{})
		s.mu.Unlock()
		if !filepath.IsAbs(path) {
			return coded("bad_path")
		}
		if err := fresh(s.unpacked()); err != nil {
			return err
		}
		m, err := backup.Extract(ctx, path, s.unpacked())
		if err != nil {
			_ = os.RemoveAll(s.unpacked())
			return err
		}
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			return err
		}
		loc := s.Zone()
		found := Status{Token: hex.EncodeToString(id[:]), Created: m.Created}
		// Written with the offset of the zone the dates are in.
		if at, err := time.Parse(time.RFC3339, m.Created); err == nil {
			found.Created = at.In(loc).Format(time.RFC3339)
		}
		if m.Last > 0 {
			found.From = time.Unix(m.First, 0).In(loc).Format(time.DateOnly)
			found.To = time.Unix(m.Last-1, 0).In(loc).Format(time.DateOnly)
		}
		s.mu.Lock()
		s.hold(found)
		s.mu.Unlock()
		*out = found
		return nil
	})
}

// hold keeps an inspected backup ready, or none; s.mu is held.
func (s *Service) hold(found Status) {
	if s.expiry != nil {
		s.expiry.Stop()
		s.expiry = nil
	}
	s.staged, s.expired = found, false
	if token := found.Token; token != "" {
		s.expiry = time.AfterFunc(keptFor, func() { s.Discard(token) })
	}
}

// drop forgets the inspected backup and removes what was unpacked of it; s.mu
// is held and no job is using it.
func (s *Service) drop() {
	s.hold(Status{})
	_ = os.RemoveAll(s.unpacked())
	s.st.Token, s.st.Unreadable = "", false
}

// Discard forgets the inspected backup that token stands for and removes what
// was unpacked of it: the user decided not to restore it. While a job runs it
// goes when that job ends.
func (s *Service) Discard(token string) Status {
	s.mu.Lock()
	// Under the lock, so that no job starts while the files go.
	if token != "" && token == s.staged.Token {
		if s.st.State == Running {
			s.expired = true
		} else {
			s.drop()
		}
	}
	s.mu.Unlock()
	return s.Status()
}

// Restore replaces all data with the inspected backup's. An automatic backup
// of the current data comes first. When that data cannot be read, the first
// call changes nothing and says so; the same token then restores, keeping the
// current files as they are.
func (s *Service) Restore(token string) (Status, bool) {
	return s.start(OpRestore, func(ctx context.Context, out *Status) error {
		s.mu.Lock()
		found := s.staged
		if token == "" || token != found.Token {
			s.mu.Unlock()
			return coded("expired")
		}
		s.hold(Status{}) // once
		s.mu.Unlock()
		err := s.Host.Exclusive(func(ctx context.Context) error { return s.replace(ctx, found.Unreadable) })
		if errors.Is(err, errCurrentDamaged) {
			found.Unreadable = true
			s.mu.Lock()
			s.hold(found)
			s.mu.Unlock()
			*out = found
			return err
		}
		_ = os.RemoveAll(s.unpacked())
		return err
	})
}

// replace runs while nothing has the files open. aside: the user has been told
// that data which cannot be read is kept as it is instead of backed up.
func (s *Service) replace(ctx context.Context, aside bool) error {
	sw := swap.Swapper{Dir: s.Layout.Dir, Fault: s.Fault}
	if err := sw.Resume(); err != nil {
		return err
	}
	current, err := backup.ReadSettings(s.Layout.Settings, s.Layout.Categories)
	if errors.Is(err, backup.ErrDamaged) || errors.Is(err, backup.ErrTooLarge) {
		return errCurrentSettings
	} else if err != nil {
		return err
	}
	// A database that a stopped write left half done is brought back first, as
	// a start would: it is not damaged, and the safety backup needs it whole.
	// Only what is in the files lets a restore go on without that.
	_, err = recovery.Run(ctx, sw, filepath.Base(s.Layout.DB), s.Now())
	switch {
	case errors.Is(err, activity.ErrNewer):
		return errCurrentNewer
	case err != nil && !errors.Is(err, activity.ErrIncompatible):
		return err
	}
	// The restore replaces names.json and corrections.json or takes them away;
	// one that is not ours to read is in no backup, so a copy of it stays.
	if err := appnames.SetAside(s.Layout.Names, s.Now()); err != nil {
		return err
	}
	if err := correctionfile.SetAside(s.Layout.Corrections, s.Now()); err != nil {
		return err
	}
	made, err := backup.Safety(ctx, s.files(), s.Layout.Backups, s.Now())
	originals := ""
	if err != nil {
		if originals, err = s.salvage(ctx, err, aside); err != nil {
			return err
		}
		made = ""
	}
	if err := s.swapIn(sw, current); err != nil {
		// The live files are as they were: the copies add nothing.
		if originals != "" && !errors.Is(err, swap.ErrUnfinished) {
			_ = os.RemoveAll(originals)
		}
		return err
	}
	// Only now is an older automatic backup no longer the way back.
	if made != "" {
		backup.Prune(made)
	}
	if originals != "" {
		s.mu.Lock()
		s.st.Aside = true
		s.mu.Unlock()
	}
	return nil
}

// swapIn puts the unpacked backup in the place of the current files, keeping of
// current's settings what a restore may not change.
func (s *Service) swapIn(sw swap.Swapper, current settings.Settings) error {
	dir := s.unpacked()
	from, err := backup.ReadSettings(filepath.Join(dir, backup.Settings), filepath.Join(dir, backup.Categories))
	if err != nil {
		return err
	}
	merged, err := settings.Restore(current, from)
	if err != nil {
		return backup.ErrDamaged
	}
	work, err := sw.Stage()
	if err != nil {
		return err
	}
	abandon := func(err error) error { return errors.Join(err, sw.Resume()) }
	database, main, categories := filepath.Base(s.Layout.DB), filepath.Base(s.Layout.Settings), filepath.Base(s.Layout.Categories)
	if err := os.Rename(filepath.Join(dir, backup.Database), filepath.Join(work, database)); err != nil {
		return abandon(err)
	}
	st := &settings.Store{Path: filepath.Join(work, main), Categories: filepath.Join(work, categories)}
	if _, err := st.Save(merged); err != nil {
		return abandon(err)
	}
	// A journal, or a write-ahead log, of the current database leaves with it:
	// the restored one must never meet it.
	// The settings leave first and are back last: a build that knows nothing of
	// an unfinished replacement, started in between, finds none and records
	// nothing before it is agreed to again.
	changes := []swap.Change{{Name: main}, {Name: database}, {Name: database + "-journal", Remove: true},
		{Name: database + "-wal", Remove: true}, {Name: database + "-shm", Remove: true}}
	_, err = os.Lstat(filepath.Join(work, categories))
	changes = append(changes, swap.Change{Name: categories, Remove: errors.Is(err, fs.ErrNotExist)})
	// The names and corrections of the backup, or none: what was merged or
	// corrected since it does not stay. They belong to the records they go with.
	for _, e := range []struct{ entry, live string }{{backup.Names, s.Layout.Names}, {backup.Corrections, s.Layout.Corrections}} {
		name := filepath.Base(e.live)
		switch err := os.Rename(filepath.Join(dir, e.entry), filepath.Join(work, name)); {
		case err == nil:
			changes = append(changes, swap.Change{Name: name})
		case errors.Is(err, fs.ErrNotExist):
			changes = append(changes, swap.Change{Name: name, Remove: true})
		default:
			return abandon(err)
		}
	}
	change, staged, err := stageLeftOut(filepath.Join(dir, backup.Sites), s.Layout.Sites, filepath.Join(work, filepath.Base(s.Layout.Sites)))
	if err != nil {
		return abandon(err)
	}
	if staged {
		changes = append(changes, change)
	}
	// A backup without a look leaves the window as it is.
	look := filepath.Base(s.Layout.Look)
	if err := os.Rename(filepath.Join(dir, backup.Look), filepath.Join(work, look)); err == nil {
		changes = append(changes, swap.Change{Name: look})
	} else if !errors.Is(err, fs.ErrNotExist) {
		return abandon(err)
	}
	return sw.Replace(changes)
}

// salvage decides what a failed safety backup means. If it is the current
// database that cannot be read, its files and the settings are copied as they
// are into a folder of their own, which nothing prunes, and the folder is
// returned. Anything else, such as a full disk or a file held, is an error.
func (s *Service) salvage(ctx context.Context, cause error, allowed bool) (string, error) {
	bad, err := backup.Unreadable(ctx, s.Layout.DB)
	switch {
	case errors.Is(err, backup.ErrNewer):
		return "", errCurrentNewer
	case err != nil || !bad:
		for _, about := range []error{backup.ErrForeign, backup.ErrDamaged, backup.ErrNewer, backup.ErrTooLarge} {
			if errors.Is(cause, about) {
				return "", errCurrentUnsaved // not about the backup file
			}
		}
		return "", cause
	case !allowed:
		return "", errCurrentDamaged
	}
	set, err := keep.NewSet(s.Layout.Unreadable, s.Now())
	if err != nil {
		return "", err
	}
	for _, path := range []string{s.Layout.DB, s.Layout.DB + "-journal", s.Layout.DB + "-wal", s.Layout.DB + "-shm",
		s.Layout.Settings, s.Layout.Categories, s.Layout.Names, s.Layout.Corrections, s.Layout.Look, s.Layout.Sites} {
		name := filepath.Base(path)
		var err error
		if s.Fault != nil {
			err = s.Fault("aside " + name)
		}
		if err == nil {
			err = keep.Copy(filepath.Join(set, name), path)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			_ = os.RemoveAll(set)
			return "", err
		}
	}
	return set, nil
}
