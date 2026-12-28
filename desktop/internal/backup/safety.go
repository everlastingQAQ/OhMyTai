package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"ohmytai/backend/activity"
)

// Kept is how many automatic backups stay.
const Kept = 3

var automatic = regexp.MustCompile(`^auto-\d{8}T\d{6}Z-\d{2}\.otbak$`)

// Safety writes an automatic backup of live into dir, the program's own. Call
// it before anything that replaces or converts the data: a restore, or a
// future change of the database format, which then also raises Schema and must
// still read the format it converts from; call Prune once that has succeeded.
// When the newest automatic backup already holds this data, it is the one
// returned and no other is made. No Store may have live.Database open and
// nothing may be writing the settings.
func Safety(ctx context.Context, live Files, dir string, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := sweep(dir); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(dir, ".snapshot-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	src := live
	src.Database = filepath.Join(work, Database)
	switch _, err := os.Lstat(live.Database); {
	case err == nil:
		if err := activity.SnapshotFile(live.Database, src.Database); err != nil {
			return "", contentError(err)
		}
	case errors.Is(err, fs.ErrNotExist):
		// Nothing recorded yet: the settings are still worth keeping.
		st, err := activity.Open(src.Database, activity.Rules{})
		if err != nil {
			return "", err
		}
		if err := st.Close(); err != nil {
			return "", err
		}
	default:
		return "", err
	}
	if names := automaticIn(dir); len(names) > 0 {
		newest := filepath.Join(dir, names[len(names)-1])
		if holds(ctx, newest, src, filepath.Join(work, "newest")) {
			return newest, nil
		}
	}
	var target string
	stamp := now.UTC().Format("20060102T150405Z")
	for n := 1; ; n++ {
		target = filepath.Join(dir, fmt.Sprintf("auto-%s-%02d%s", stamp, n, Extension))
		if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil || n == 99 {
			return "", errors.New("backup: no free name")
		}
	}
	if _, err := Write(ctx, target, src, now); err != nil {
		return "", err
	}
	return target, nil
}

// holds reports whether the backup at path is sound and has the data of src.
// into is a directory to unpack it in, which does not exist.
func holds(ctx context.Context, path string, src Files, into string) bool {
	if os.Mkdir(into, 0o700) != nil {
		return false
	}
	if _, err := Extract(ctx, path, into); err != nil {
		return false
	}
	if !sameDatabase(src.Database, filepath.Join(into, Database)) {
		return false
	}
	a, err := ReadSettings(src.Settings, src.Categories)
	if err != nil {
		return false
	}
	b, err := ReadSettings(filepath.Join(into, Settings), filepath.Join(into, Categories))
	if err != nil {
		return false
	}
	a.Rev, b.Rev = 0, 0 // counts saves, not what was saved
	names, err := readNames(src.Names)
	if err != nil {
		return false
	}
	held, err := readNames(filepath.Join(into, Names))
	if err != nil || !reflect.DeepEqual(names, held) {
		return false
	}
	corrections, err := readCorrections(src.Corrections)
	if err != nil {
		return false
	}
	heldCorrections, err := readCorrections(filepath.Join(into, Corrections))
	if err != nil || !slices.Equal(corrections, heldCorrections) {
		return false
	}
	omit, err := readLeftOut(src.Sites)
	if err != nil {
		return false
	}
	heldOmit, err := readLeftOut(filepath.Join(into, Sites))
	if err != nil || !slices.Equal(omit, heldOmit) {
		return false
	}
	look, err := optional(src.Look, maxLook)
	if err != nil && !errors.Is(err, ErrTooLarge) {
		return false
	}
	if !lookable(look) {
		look = nil
	}
	kept, err := optional(filepath.Join(into, Look), maxLook)
	return err == nil && bytes.Equal(look, kept) && reflect.DeepEqual(a, b)
}

// sameDatabase compares two copies that VACUUM INTO made, apart from the
// header's counters (https://sqlite.org/fileformat2.html#database_header): the
// change counter, the schema cookie, and which version wrote last. They differ
// between copies of the same rows.
func sameDatabase(a, b string) bool {
	x, err := os.Open(a)
	if err != nil {
		return false
	}
	defer x.Close()
	y, err := os.Open(b)
	if err != nil {
		return false
	}
	defer y.Close()
	p, q := make([]byte, 64<<10), make([]byte, 64<<10)
	for first := true; ; first = false {
		n, errA := io.ReadFull(x, p)
		m, errB := io.ReadFull(y, q)
		if n != m {
			return false
		}
		if first && n >= 100 {
			for _, field := range [][2]int{{24, 28}, {40, 44}, {92, 100}} {
				clear(p[field[0]:field[1]])
				clear(q[field[0]:field[1]])
			}
		}
		if !bytes.Equal(p[:n], q[:n]) {
			return false
		}
		if errA != nil || errB != nil {
			ended := func(err error) bool { return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) }
			return ended(errA) && ended(errB)
		}
	}
}

// sweep drops what a killed backup left.
func sweep(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if name := e.Name(); strings.HasPrefix(name, ".snapshot-") {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// automaticIn lists the automatic backups in dir, oldest first.
func automaticIn(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && automatic.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	return names
}

// Prune drops all but the newest Kept automatic backups in the directory of
// made, which stays even if the clock has gone back. It removes only files
// named as Safety names them.
func Prune(made string) {
	dir, keep := filepath.Dir(made), filepath.Base(made)
	older := slices.DeleteFunc(automaticIn(dir), func(n string) bool { return n == keep })
	for i := range len(older) - (Kept - 1) {
		_ = os.Remove(filepath.Join(dir, older[i]))
	}
}
