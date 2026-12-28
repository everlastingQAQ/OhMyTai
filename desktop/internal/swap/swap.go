// Package swap replaces a set of files in one directory as one step: after a
// failure or a kill at any moment, Resume leaves either all of the old files or
// all of the new ones. It knows nothing about what the files hold.
//
// The protocol, all inside <dir>/swap:
//
//  1. New files are staged in new/. Nothing live is touched.
//  2. plan.json is written durably with the state "applying". From here on
//     the change is decided.
//  3. Every live file of the set is renamed to old/, in the order given; only
//     then does each staged file take its place, in the reverse order. So a new
//     file never stands beside an old one of the same set, such as a journal of
//     another database, and the first file of the set is the last to be back.
//  4. plan.json says "done", and the work directory goes. A change killed
//     between 3 and 4 has nothing left to remove: what stands under a removed
//     name by then was made since, beside the new files, and stays.
//
// A step that fails is undone at once (state "undoing"). A kill is finished by
// Resume in the direction the plan says. Both directions can be repeated from
// any point they stopped at: every step looks before it moves.
package swap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"ohmytai/desktop/internal/durable"
)

// Change is one file of the set: replaced by the staged file of the same name,
// or, with Remove, taken away.
type Change struct {
	Name   string
	Remove bool
}

var (
	// ErrUnfinished means the directory may hold a mix of old and new files.
	// Nothing may read them before Resume has succeeded.
	ErrUnfinished = errors.New("swap: replacement is unfinished")
	ErrPlan       = errors.New("swap: invalid plan")
	// ErrLeftover means the work directory of an earlier change could not be
	// emptied. The live files are whole, but what is left there would be taken
	// for the next change's own, so none is begun.
	ErrLeftover = errors.New("swap: the work directory cannot be emptied")
	errMissing  = errors.New("swap: a staged file is gone")
)

const (
	applying = "applying"
	undoing  = "undoing"
	done     = "done"
)

type entry struct {
	Name string `json:"name"`
	Old  bool   `json:"old"` // there was a live file
	New  bool   `json:"new"` // a staged file takes its place
}

type plan struct {
	Version int     `json:"version"`
	State   string  `json:"state"`
	Files   []entry `json:"files"`
}

// Swapper works on the files of Dir.
type Swapper struct {
	Dir string
	// Fault, when set, runs before each step that changes the disk. Its error
	// is that step's failure. Tests only.
	Fault func(step string) error
}

func (s Swapper) work() string           { return filepath.Join(s.Dir, "swap") }
func (s Swapper) planPath() string       { return filepath.Join(s.work(), "plan.json") }
func (s Swapper) live(n string) string   { return filepath.Join(s.Dir, n) }
func (s Swapper) staged(n string) string { return filepath.Join(s.work(), "new", n) }
func (s Swapper) kept(n string) string   { return filepath.Join(s.work(), "old", n) }

func (s Swapper) fault(step string) error {
	if s.Fault == nil {
		return nil
	}
	return s.Fault(step)
}

// Stage gives an empty directory to put the new files in, under the names they
// are to have. Replace takes them from there.
func (s Swapper) Stage() (string, error) {
	if err := s.Resume(); err != nil {
		return "", err
	}
	if err := os.RemoveAll(s.work()); err != nil {
		return "", fmt.Errorf("%w: %w", ErrLeftover, err)
	}
	if err := absent(s.work()); err != nil {
		return "", err
	}
	dir := filepath.Join(s.work(), "new")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// Replace makes the changes, using the files staged since Stage. When it
// returns an error other than ErrUnfinished, the old files are all in place.
func (s Swapper) Replace(changes []Change) error {
	// Of the work directory, only the staged files may be there. A plan would
	// be a change still to be finished.
	if err := absent(s.planPath()); err != nil {
		return ErrUnfinished
	}
	if err := absent(filepath.Join(s.work(), "old")); err != nil {
		return err
	}
	p, err := s.plan(changes)
	if err != nil {
		s.discard()
		return err
	}
	if err := os.MkdirAll(filepath.Join(s.work(), "old"), 0o700); err != nil {
		s.discard()
		return err
	}
	if err := s.write(p); err != nil {
		// The plan may or may not have reached the disk.
		if s.remove() != nil {
			return ErrUnfinished
		}
		return err
	}
	if err := s.apply(p); err != nil {
		p.State = undoing
		// Without the new state a kill now would finish the change instead,
		// which is just as whole.
		_ = s.write(p)
		if s.undo(p) != nil || s.remove() != nil {
			return ErrUnfinished
		}
		return err
	}
	p.State = done
	// Failing to note it only means Resume looks at every file again.
	_ = s.write(p)
	_ = s.remove()
	return nil
}

func (s Swapper) plan(changes []Change) (plan, error) {
	p := plan{Version: 1, State: applying}
	for _, c := range changes {
		if !plain(c.Name) {
			return p, ErrPlan
		}
		old, err := exists(s.live(c.Name))
		if err != nil {
			return p, err
		}
		if !c.Remove {
			info, err := os.Lstat(s.staged(c.Name))
			if err != nil || !info.Mode().IsRegular() {
				return p, ErrPlan
			}
			if err := sync(s.staged(c.Name)); err != nil {
				return p, err
			}
		}
		p.Files = append(p.Files, entry{c.Name, old, !c.Remove})
	}
	return p, nil
}

// Resume finishes what a kill or a failed undo left. It is safe to call when
// there is nothing to do.
func (s Swapper) Resume() error {
	b, err := os.ReadFile(s.planPath())
	if errors.Is(err, fs.ErrNotExist) {
		s.discard()
		return nil
	}
	if err != nil {
		return ErrUnfinished
	}
	var p plan
	if json.Unmarshal(b, &p) != nil || p.Version != 1 {
		return ErrUnfinished
	}
	for _, f := range p.Files {
		if !plain(f.Name) {
			return ErrUnfinished
		}
	}
	switch p.State {
	case applying:
		// Without one of the new files the change cannot be completed: all
		// the old ones come back.
		if err = s.apply(p); errors.Is(err, errMissing) {
			p.State = undoing
			_ = s.write(p)
			err = s.undo(p)
		}
	case undoing:
		err = s.undo(p)
	case done:
		err = nil
	default:
		err = ErrPlan
	}
	if err != nil || s.remove() != nil {
		return ErrUnfinished
	}
	return nil
}

// apply sets every old file aside and only then places the new ones.
func (s Swapper) apply(p plan) error {
	placed, err := s.allPlaced(p)
	if err != nil {
		return err
	}
	for _, f := range p.Files {
		// The removals came before the first new file arrived. With all of
		// them arrived, a file under such a name is one of theirs.
		if !f.Old && f.New || !f.New && placed {
			continue
		}
		kept, err := exists(s.kept(f.Name))
		if err != nil {
			return err
		}
		live, err := exists(s.live(f.Name))
		if err != nil {
			return err
		}
		// A name to be removed is looked at whatever the plan found: a journal
		// can have appeared since, left by a program that knows nothing of this.
		switch {
		case !kept && (f.Old || live):
			if err := s.rename("keep "+f.Name, s.live(f.Name), s.kept(f.Name)); err != nil {
				return err
			}
		case kept && live && !f.New:
			// It came after the old one left: it belongs to none of the new files.
			if err := s.fault("drop " + f.Name); err != nil {
				return err
			}
			if err := os.Remove(s.live(f.Name)); err != nil {
				return err
			}
		}
	}
	for i := len(p.Files) - 1; i >= 0; i-- {
		f := p.Files[i]
		if !f.New {
			continue
		}
		waiting, err := exists(s.staged(f.Name))
		if err != nil {
			return err
		}
		if waiting {
			if err := s.rename("place "+f.Name, s.staged(f.Name), s.live(f.Name)); err != nil {
				return err
			}
			continue
		}
		// It has left new/: it must be in its place.
		placed, err := exists(s.live(f.Name))
		if err != nil {
			return err
		}
		if !placed {
			return errMissing
		}
	}
	return nil
}

// allPlaced reports that the change brings new files and none is left to place.
func (s Swapper) allPlaced(p plan) (bool, error) {
	brings := false
	for _, f := range p.Files {
		if !f.New {
			continue
		}
		waiting, err := exists(s.staged(f.Name))
		if err != nil || waiting {
			return false, err
		}
		brings = true
	}
	return brings, nil
}

// undo goes backwards: the placed files return, then the old ones come back.
func (s Swapper) undo(p plan) error {
	for _, f := range p.Files {
		kept, err := exists(s.kept(f.Name))
		if err != nil {
			return err
		}
		// The live file is the new one once the staged one has left, and, if
		// there was an old one, only after that one was kept.
		if !f.New || !kept && f.Old {
			continue
		}
		waiting, err := exists(s.staged(f.Name))
		if err != nil {
			return err
		}
		placed, err := exists(s.live(f.Name))
		if err != nil {
			return err
		}
		if !waiting && placed {
			if err := s.rename("return "+f.Name, s.live(f.Name), s.staged(f.Name)); err != nil {
				return err
			}
		}
	}
	for i := len(p.Files) - 1; i >= 0; i-- {
		f := p.Files[i]
		kept, err := exists(s.kept(f.Name))
		if err != nil {
			return err
		}
		if kept {
			if err := s.rename("restore "+f.Name, s.kept(f.Name), s.live(f.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s Swapper) rename(step, from, to string) error {
	if err := s.fault(step); err != nil {
		return err
	}
	return durable.Replace(from, to)
}

func (s Swapper) write(p plan) error {
	if err := s.fault("plan " + p.State); err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	tmp := s.planPath() + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return durable.Replace(tmp, s.planPath())
}

// remove drops the plan first: what is left after it is only litter.
func (s Swapper) remove() error {
	if err := s.fault("plan remove"); err != nil {
		return err
	}
	if err := os.Remove(s.planPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	durable.SyncDir(s.work())
	s.discard()
	return nil
}

// discard removes the work directory, which has no plan.
func (s Swapper) discard() { _ = os.RemoveAll(s.work()) }

func plain(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && filepath.IsLocal(name)
}

// absent is nil only when nothing is at path.
func absent(path string) error {
	there, err := exists(path)
	if err == nil && there {
		err = fs.ErrExist
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLeftover, err)
	}
	return nil
}

func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func sync(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
