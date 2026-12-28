package swap

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The set: one file replaced, one removed, one added, one replaced.
var changes = []Change{{Name: "journal", Remove: true}, {Name: "data"}, {Name: "added"}, {Name: "gone", Remove: true}, {Name: "settings"}}

const oldState = "data=old gone=old journal=old settings=old"
const newState = "added=new data=new settings=new"

func setup(t *testing.T) (Swapper, []Change) {
	t.Helper()
	s := Swapper{Dir: t.TempDir()}
	for _, name := range []string{"data", "journal", "settings", "gone"} {
		put(t, s.live(name), "old")
	}
	put(t, s.live("other"), "untouched")
	stage(t, s)
	return s, changes
}

func stage(t *testing.T, s Swapper) {
	t.Helper()
	dir, err := s.Stage()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		if !c.Remove {
			put(t, filepath.Join(dir, c.Name), "new")
		}
	}
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func state(t *testing.T, s Swapper) string {
	t.Helper()
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || e.Name() == "other" {
			continue
		}
		b, err := os.ReadFile(s.live(e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, e.Name()+"="+string(b))
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func clean(t *testing.T, s Swapper) {
	t.Helper()
	if _, err := os.Lstat(s.work()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("work directory left", err)
	}
	if b, _ := os.ReadFile(s.live("other")); string(b) != "untouched" {
		t.Fatal("touched a file outside the set")
	}
}

// steps lists every step of a change that succeeds.
func steps(t *testing.T) []string {
	t.Helper()
	s, set := setup(t)
	var out []string
	s.Fault = func(step string) error { out = append(out, step); return nil }
	if err := s.Replace(set); err != nil {
		t.Fatal(err)
	}
	if got := state(t, s); got != newState {
		t.Fatal(got)
	}
	clean(t, s)
	return out
}

func TestReplace(t *testing.T) {
	got := steps(t)
	if !slices.Contains(got, "plan applying") || !slices.Contains(got, "keep journal") || len(got) < 8 {
		t.Fatal(got)
	}
}

// A step that fails leaves the old files, or, once all are in place, the new.
func TestFailureAtEveryStep(t *testing.T) {
	for i, name := range steps(t) {
		t.Run(fmt.Sprint(i, " ", name), func(t *testing.T) {
			s, set := setup(t)
			n := 0
			s.Fault = func(string) error {
				n++
				if n-1 == i {
					return errors.New("disk full")
				}
				return nil
			}
			err := s.Replace(set)
			switch got := state(t, s); {
			case err == nil && got == newState:
			case err != nil && !errors.Is(err, ErrUnfinished) && got == oldState:
			default:
				t.Fatal(err, got)
			}
			s.Fault = nil
			if e := s.Resume(); e != nil {
				t.Fatal(e)
			}
			clean(t, s)
		})
	}
}

type killed struct{}

// kill runs f and stops it dead at the nth step, as a crash would.
func kill(s *Swapper, n int, f func() error) (died bool) {
	count := 0
	s.Fault = func(string) error {
		if count == n {
			panic(killed{})
		}
		count++
		return nil
	}
	defer func() {
		s.Fault = nil
		if r := recover(); r != nil {
			if _, ok := r.(killed); !ok {
				panic(r)
			}
			died = true
		}
	}()
	_ = f()
	return false
}

// Killed anywhere, and killed again anywhere while finishing, the next start
// ends with one whole set.
func TestKillAtEveryStep(t *testing.T) {
	total := len(steps(t))
	for first := range total {
		for second := 0; ; second++ {
			s, set := setup(t)
			if !kill(&s, first, func() error { return s.Replace(set) }) {
				t.Fatal("not killed at", first)
			}
			again := kill(&s, second, s.Resume)
			if err := s.Resume(); err != nil {
				t.Fatal(first, second, err)
			}
			got := state(t, s)
			// Before the plan is written nothing has changed; after it the
			// change is carried out.
			want := newState
			if first == 0 {
				want = oldState
			}
			if got != want {
				t.Fatal(first, second, got)
			}
			clean(t, s)
			if !again {
				break
			}
		}
	}
}

// A failure and then a kill while undoing.
func TestKillWhileUndoing(t *testing.T) {
	total := len(steps(t))
	for failAt := 1; failAt < total; failAt++ {
		for after := 1; ; after++ {
			s, set := setup(t)
			count, died := 0, false
			s.Fault = func(string) error {
				count++
				if count-1 == failAt {
					return errors.New("locked")
				}
				if count-1 == failAt+after {
					panic(killed{})
				}
				return nil
			}
			func() {
				defer func() {
					if recover() != nil {
						died = true
					}
				}()
				_ = s.Replace(set)
			}()
			s.Fault = nil
			if err := s.Resume(); err != nil {
				t.Fatal(failAt, after, err)
			}
			if got := state(t, s); got != oldState && got != newState {
				t.Fatal(failAt, after, got)
			}
			clean(t, s)
			if !died {
				break
			}
		}
	}
}

// A file that stays locked leaves the change unfinished, and says so, until it
// is free.
func TestUndoThatCannotFinish(t *testing.T) {
	s, set := setup(t)
	locked := false
	s.Fault = func(step string) error {
		if step == "place settings" {
			locked = true
		}
		if locked && step != "plan undoing" {
			return errors.New("locked")
		}
		return nil
	}
	if err := s.Replace(set); !errors.Is(err, ErrUnfinished) {
		t.Fatal(err)
	}
	if err := s.Resume(); !errors.Is(err, ErrUnfinished) {
		t.Fatal(err)
	}
	if _, err := s.Stage(); !errors.Is(err, ErrUnfinished) {
		t.Fatal("began another change", err)
	}
	s.Fault = nil
	if err := s.Resume(); err != nil || state(t, s) != oldState {
		t.Fatal(err, state(t, s))
	}
	clean(t, s)
}

func TestRefused(t *testing.T) {
	s, _ := setup(t)
	for _, c := range []Change{{Name: "../data", Remove: true}, {Name: "", Remove: true}, {Name: "swap/x", Remove: true}, {Name: "missing"}} {
		stage(t, s)
		if err := s.Replace([]Change{c}); !errors.Is(err, ErrPlan) {
			t.Fatal(c, err)
		}
		if state(t, s) != oldState {
			t.Fatal(c, state(t, s))
		}
	}
	// A plan that cannot be read is not guessed at.
	if err := os.MkdirAll(s.work(), 0o700); err != nil {
		t.Fatal(err)
	}
	put(t, s.planPath(), "{")
	if err := s.Resume(); !errors.Is(err, ErrUnfinished) {
		t.Fatal(err)
	}
}

// Something left in the work directory that cannot be removed is never taken
// for this change's own: no change begins, and the live files are untouched.
func TestLeftoverRefusesTheNextChange(t *testing.T) {
	for _, held := range []string{"old", "new"} {
		t.Run(held, func(t *testing.T) {
			s := Swapper{Dir: t.TempDir()}
			for _, name := range []string{"data", "journal", "settings", "gone"} {
				put(t, s.live(name), "old")
			}
			put(t, s.live("other"), "untouched")
			dir := filepath.Join(s.work(), held)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(dir, "data"), "stale")
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(dir, 0o700) })
			if os.Remove(filepath.Join(dir, "data")) == nil {
				t.Skip("this user removes any file")
			}
			if _, err := s.Stage(); !errors.Is(err, ErrLeftover) {
				t.Fatal("began another change", err)
			}
			if held == "old" {
				if err := s.Replace(changes); !errors.Is(err, ErrLeftover) {
					t.Fatal(err)
				}
			}
			if state(t, s) != oldState {
				t.Fatal(state(t, s))
			}
			os.Chmod(dir, 0o700)
			stage(t, s)
			if err := s.Replace(changes); err != nil || state(t, s) != newState {
				t.Fatal(err, state(t, s))
			}
			clean(t, s)
		})
	}
}

// A staged file that has gone does not take the live one with it: the old
// files all come back.
func TestMissingStagedFileKeepsTheOld(t *testing.T) {
	for _, gone := range []string{"data", "added", "settings"} {
		for at := range steps(t) {
			s, set := setup(t)
			if !kill(&s, at, func() error { return s.Replace(set) }) {
				t.Fatal("not killed")
			}
			if os.Remove(s.staged(gone)) != nil {
				continue // already in its place
			}
			err := s.Resume()
			got := state(t, s)
			if err != nil || got != oldState {
				t.Fatal(gone, at, err, got)
			}
			clean(t, s)
		}
	}
}

// Every old file leaves before any new one arrives, whatever the order asked
// for: a new database never stands beside an old journal.
func TestOldFilesLeaveFirst(t *testing.T) {
	got := steps(t)
	lastKeep, firstPlace := -1, len(got)
	for i, step := range got {
		if strings.HasPrefix(step, "keep ") {
			lastKeep = i
		} else if strings.HasPrefix(step, "place ") {
			firstPlace = min(firstPlace, i)
		}
	}
	if lastKeep < 0 || firstPlace == len(got) || lastKeep > firstPlace {
		t.Fatal(got)
	}
}

// The first file of the set is gone from the moment anything moves until the
// set is whole, one way or the other: whoever needs it, and knows nothing of
// the work directory, finds nothing to go on rather than a mix.
func TestFirstFileIsTheLastBack(t *testing.T) {
	set := []Change{{Name: "settings"}, {Name: "data"}, {Name: "journal", Remove: true}}
	begin := func() Swapper {
		s := Swapper{Dir: t.TempDir()}
		for _, name := range []string{"settings", "data", "journal"} {
			put(t, s.live(name), "old")
		}
		put(t, s.live("other"), "untouched")
		dir, err := s.Stage()
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(dir, "settings"), "new")
		put(t, filepath.Join(dir, "data"), "new")
		return s
	}
	whole := func(s Swapper, when string) {
		if got := state(t, s); strings.Contains(got, "settings=") &&
			got != "data=old journal=old settings=old" && got != "data=new settings=new" {
			t.Fatal(when, got)
		}
	}
	const steps = 16 // more than the change and its undoing take
	// A kill anywhere, going forward or, after a step has failed, going back.
	for fail := -1; fail < steps; fail++ {
		for die := range steps {
			s := begin()
			n := 0
			s.Fault = func(string) error {
				n++
				switch n - 1 {
				case die:
					panic(killed{})
				case fail:
					return errors.New("no")
				}
				return nil
			}
			func() {
				defer func() { recover() }()
				_ = s.Replace(set)
			}()
			whole(s, fmt.Sprint("fail ", fail, " die ", die))
		}
	}
}

// A file to be removed that appears after the plan, as a journal of a program
// run in between does, does not stay beside the new files.
func TestLateJournalDoesNotStay(t *testing.T) {
	for at, step := range steps(t) {
		if !strings.HasPrefix(step, "keep ") && !strings.HasPrefix(step, "place ") {
			continue
		}
		for _, there := range []bool{false, true} {
			s, set := setup(t)
			if !there {
				if err := os.Remove(s.live("journal")); err != nil {
					t.Fatal(err)
				}
			}
			// Without a journal there are fewer steps to die at.
			if !kill(&s, at, func() error { return s.Replace(set) }) {
				continue
			}
			if _, err := os.Lstat(s.live("journal")); err == nil {
				continue // the old one has not left yet
			}
			put(t, s.live("journal"), "late")
			want := newState
			// Killed before "plan done": the change is complete, and the
			// journal is that of the new files.
			if left, err := os.ReadDir(filepath.Join(s.work(), "new")); err == nil && len(left) == 0 {
				want = "added=new data=new journal=late settings=new"
			}
			if err := s.Resume(); err != nil || state(t, s) != want {
				t.Fatal(there, at, step, err, state(t, s))
			}
			clean(t, s)
		}
	}
}
