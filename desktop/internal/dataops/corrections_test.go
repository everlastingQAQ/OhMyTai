package dataops

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"ohmytai/backend/activity/correction"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/backup"
	"ohmytai/desktop/internal/correctionfile"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/settings"
)

func put(t *testing.T, path string, l correction.List) {
	t.Helper()
	if err := (&correctionfile.Store{Path: path}).Save(l); err != nil {
		t.Fatal(err)
	}
}

func listOf(t *testing.T, path string) correction.List {
	t.Helper()
	l, state := (&correctionfile.Store{Path: path}).Load()
	if state != correctionfile.StateOK {
		t.Fatal(state)
	}
	return l
}

// backupWith is a backup of l with its corrections.
func backupWith(t *testing.T, l paths.Layout) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "corrected"+backup.Extension)
	files := backup.Files{Database: l.DB, Settings: l.Settings, Categories: l.Categories, Names: l.Names, Corrections: l.Corrections}
	if _, err := backup.Write(t.Context(), path, files, time.Now()); err != nil {
		t.Fatal(err)
	}
	return path
}

var (
	theirs = correction.List{{ID: 1, Start: 1000, End: 2000, Made: 3000}}
	mine   = correction.List{{ID: 4, Start: 5000, End: 6000, App: "Editor", Category: "work", Made: 7000}}
)

// A restore replaces the corrections together with the records, and the safety
// backup holds the ones that were there.
func TestRestoreReplacesCorrections(t *testing.T) {
	from := profile(t, 30)
	put(t, from.Corrections, theirs)
	with := backupWith(t, from)
	without := backupOf(t, profile(t, 10))

	l := profile(t, 20)
	put(t, l.Corrections, mine)
	s := service(l, &direct{})
	if st := restore(s, inspect(t, s, with).Token); st.State != Done {
		t.Fatal(st)
	}
	if got := listOf(t, l.Corrections); !slices.Equal(got, theirs) {
		t.Fatal(got)
	}
	// What was there is in the automatic backup, and comes back from it.
	automatic, err := filepath.Glob(filepath.Join(l.Backups, "auto-*"+backup.Extension))
	if err != nil || len(automatic) != 1 {
		t.Fatal(automatic, err)
	}
	if st := restore(s, inspect(t, s, automatic[0]).Token); st.State != Done {
		t.Fatal(st)
	}
	if got := listOf(t, l.Corrections); !slices.Equal(got, mine) {
		t.Fatal(got)
	}
	// A backup without any takes them away: they belong to their records.
	if st := restore(s, inspect(t, s, without).Token); st.State != Done {
		t.Fatal(st)
	}
	if _, err := os.Stat(l.Corrections); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// A file this program cannot read is in no backup: a copy of it stays.
func TestRestoreSetsUnreadableCorrectionsAside(t *testing.T) {
	without := backupOf(t, profile(t, 10))
	l := profile(t, 20)
	newer := []byte(`{"version":2,"corrections":[],"more":true}`)
	if err := os.WriteFile(l.Corrections, newer, 0o600); err != nil {
		t.Fatal(err)
	}
	s := service(l, &direct{})
	if st := restore(s, inspect(t, s, without).Token); st.State != Done {
		t.Fatal(st)
	}
	kept, err := filepath.Glob(l.Corrections + ".bad-*")
	if err != nil || len(kept) != 1 {
		t.Fatal(kept, err)
	}
	if b, err := os.ReadFile(kept[0]); err != nil || string(b) != string(newer) {
		t.Fatal(string(b), err)
	}
}

type corrected struct {
	copying
	list correction.List
}

func (c *corrected) Snapshot(ctx context.Context, dst string) (settings.Settings, appnames.Doc, correction.List, error) {
	set, names, _, err := c.copying.Snapshot(ctx, dst)
	return set, names, c.list, err
}

// A backup made by the program carries the corrections in force.
func TestBackupCarriesCorrections(t *testing.T) {
	l := profile(t, 20)
	s := service(l, &corrected{copying{dir: l}, mine})
	target := filepath.Join(t.TempDir(), "made"+backup.Extension)
	s.Backup(target)
	if st := wait(s); st.State != Done {
		t.Fatal(st)
	}
	dir := t.TempDir()
	m, err := backup.Extract(t.Context(), target, dir)
	if err != nil || m.Version != 4 {
		t.Fatal(m.Version, err)
	}
	if got := listOf(t, filepath.Join(dir, backup.Corrections)); !slices.Equal(got, mine) {
		t.Fatal(got)
	}
}

// Once every correction is undone the file says that there is none. A backup
// is then as one without corrections, which older builds read.
func TestEveryCorrectionUndoneIsNoCorrections(t *testing.T) {
	from := profile(t, 20)
	put(t, from.Corrections, theirs)
	put(t, from.Corrections, nil)
	if _, err := os.Stat(from.Corrections); err != nil {
		t.Fatal("the premise: a file with an empty list", err)
	}
	dir := t.TempDir()
	m, err := backup.Extract(t.Context(), backupWith(t, from), dir)
	if err != nil || m.Version >= 4 || m.Corrections != nil {
		t.Fatal(m.Version, m.Corrections, err)
	}
	if _, err := os.Stat(filepath.Join(dir, backup.Corrections)); !os.IsNotExist(err) {
		t.Fatal(err)
	}

	l := profile(t, 10)
	put(t, l.Corrections, mine)
	put(t, l.Corrections, nil)
	s := service(l, &direct{})
	if st := restore(s, inspect(t, s, backupOf(t, from)).Token); st.State != Done {
		t.Fatal(st)
	}
	if left, err := filepath.Glob(l.Corrections + "*"); err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}
}
