// Package recovery brings back a database that a stopped write, such as a
// power cut during a commit, left with its rollback journal.
//
// The originals are copied aside first and never changed. SQLite rolls the
// journal back on a second copy, which is verified; only then do the recovered
// database and the absence of its journal replace the originals, as one step.
// Unknown formats and WAL mode are not touched.
package recovery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/keep"
	"ohmytai/desktop/internal/swap"
)

// Kept is how many sets of originals stay.
const Kept = 3

const dirName = "recovery"

var stamped = regexp.MustCompile(`^\d{8}T\d{6}Z(-\d+)?$`)

// Run recovers s.Dir/name if it needs that. It reports whether it did. With an
// error the database and its journal are as they were, unless the error is
// swap.ErrUnfinished, which s.Resume finishes.
func Run(ctx context.Context, s swap.Swapper, name string, now time.Time) (recovered bool, err error) {
	db := filepath.Join(s.Dir, name)
	if err := step(s, "look "+name); err != nil {
		return false, err
	}
	needed, err := activity.Interrupted(db)
	if err != nil || !needed {
		return false, err
	}
	if err := step(s, "new set"); err != nil {
		return false, err
	}
	aside, err := keep.NewSet(filepath.Join(s.Dir, dirName), now)
	if err != nil {
		return false, err
	}
	defer func() {
		// Without a result the copies are of no use: the originals are there.
		if err != nil && !errors.Is(err, swap.ErrUnfinished) {
			_ = os.RemoveAll(aside)
		}
	}()
	pair := []string{name, name + "-journal"}
	for _, n := range pair {
		if err := copyFile(s, filepath.Join(aside, n), filepath.Join(s.Dir, n)); err != nil {
			return false, err
		}
	}
	if err := step(s, "stage"); err != nil {
		return false, err
	}
	work, err := s.Stage()
	if err != nil {
		return false, err
	}
	for _, n := range pair {
		if err := copyFile(s, filepath.Join(work, n), filepath.Join(aside, n)); err != nil {
			return false, errors.Join(err, s.Resume())
		}
	}
	if err := step(s, "roll back"); err != nil {
		return false, errors.Join(err, s.Resume())
	}
	if _, err := activity.Recover(ctx, filepath.Join(work, name)); err != nil {
		return false, errors.Join(err, s.Resume())
	}
	// The database is set aside before its journal, so that no moment leaves
	// a torn database without one; the new one comes after both have left.
	if err := s.Replace([]swap.Change{{Name: name}, {Name: name + "-journal", Remove: true}}); err != nil {
		return false, err
	}
	prune(filepath.Join(s.Dir, dirName), filepath.Base(aside))
	return true, nil
}

// step is where a test makes what comes next fail, as s.Fault does for the
// replacement's own steps.
func step(s swap.Swapper, name string) error {
	if s.Fault == nil {
		return nil
	}
	return s.Fault(name)
}

func copyFile(s swap.Swapper, to, from string) error {
	if err := step(s, "copy "+filepath.Base(to)); err != nil {
		return err
	}
	return keep.Copy(to, from)
}

func prune(root, made string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	var older []string
	for _, e := range entries {
		if e.IsDir() && stamped.MatchString(e.Name()) && e.Name() != made {
			older = append(older, e.Name())
		}
	}
	slices.Sort(older)
	for i := range len(older) - (Kept - 1) {
		_ = os.RemoveAll(filepath.Join(root, older[i]))
	}
}
