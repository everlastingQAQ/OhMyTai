package recovery

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/swap"
	"ohmytai/desktop/internal/testlimit"
)

const name = "ohmytai.db"

var now = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

// torn is a data directory as a power cut in the middle of a commit leaves it:
// pages of the database written over, the journal still there.
func torn(t *testing.T) (s swap.Swapper, intact int64, files map[string]string) {
	t.Helper()
	from := filepath.Join(t.TempDir(), name)
	st, err := activity.Open(from, activity.Rules{Apps: map[string]activity.Rule{"Editor": {}}})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	var batch []activity.Event
	for i := range 2000 {
		at := start.Add(time.Duration(i) * 20 * time.Second)
		batch = append(batch, activity.Event{Start: at, End: at.Add(10 * time.Second), App: "Editor", State: activity.Active})
	}
	for at := 0; at < len(batch); at += 500 {
		if err := st.Record(t.Context(), batch[at:at+500]...); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	sum, err := activity.Inspect(t.Context(), from)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", from)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	if _, err := raw.Exec("PRAGMA cache_size=1; BEGIN; DELETE FROM spans WHERE start_s % 3 = 0; UPDATE spans SET end_s = end_s + 1"); err != nil {
		t.Fatal(err)
	}
	s = swap.Swapper{Dir: t.TempDir()}
	files = map[string]string{}
	for _, n := range []string{name, name + "-journal"} {
		b, err := os.ReadFile(from + n[len(name):])
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(s.Dir, n), b)
		files[n] = string(b)
	}
	if _, err := raw.Exec("ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	return s, sum.Rows, files
}

func put(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func untouched(t *testing.T, s swap.Swapper, files map[string]string) {
	t.Helper()
	for n, want := range files {
		if b, err := os.ReadFile(filepath.Join(s.Dir, n)); err != nil || string(b) != want {
			t.Fatal("original changed", n, err)
		}
	}
}

func recovered(t *testing.T, s swap.Swapper, rows int64) {
	t.Helper()
	got, err := activity.Inspect(t.Context(), filepath.Join(s.Dir, name))
	if err != nil || got.Rows != rows {
		t.Fatal(got, err)
	}
	if _, err := os.Lstat(filepath.Join(s.Dir, name+"-journal")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("journal left", err)
	}
	if _, err := os.Lstat(filepath.Join(s.Dir, "swap")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("work left", err)
	}
}

func sets(s swap.Swapper) []string {
	out, _ := filepath.Glob(filepath.Join(s.Dir, dirName, "*"))
	return out
}

func TestRecovers(t *testing.T) {
	s, rows, files := torn(t)
	done, err := Run(t.Context(), s, name, now)
	if !done || err != nil {
		t.Fatal(done, err)
	}
	recovered(t, s, rows)
	// The originals are kept as they were.
	aside := sets(s)
	if len(aside) != 1 {
		t.Fatal(aside)
	}
	untouched(t, swap.Swapper{Dir: aside[0]}, files)
	// Nothing to do the next time.
	if done, err := Run(t.Context(), s, name, now); done || err != nil || len(sets(s)) != 1 {
		t.Fatal(done, err)
	}
}

func steps(t *testing.T) []string {
	t.Helper()
	s, _, _ := torn(t)
	var out []string
	s.Fault = func(step string) error { out = append(out, step); return nil }
	if done, err := Run(t.Context(), s, name, now); !done || err != nil {
		t.Fatal(done, err)
	}
	return out
}

func TestFailureAtEveryStep(t *testing.T) {
	for i, step := range steps(t) {
		t.Run(fmt.Sprint(i, " ", step), func(t *testing.T) {
			s, rows, files := torn(t)
			n := 0
			s.Fault = func(string) error {
				if n++; n-1 == i {
					return errors.New("no")
				}
				return nil
			}
			done, err := Run(t.Context(), s, name, now)
			if done {
				// A failed tidying up is finished by the next start.
				s.Fault = nil
				if err := s.Resume(); err != nil {
					t.Fatal(err)
				}
				recovered(t, s, rows)
				return
			}
			if err == nil || errors.Is(err, swap.ErrUnfinished) {
				t.Fatal(err)
			}
			untouched(t, s, files)
			if len(sets(s)) != 0 {
				t.Fatal("copies left", sets(s))
			}
			// And it works once the trouble has passed.
			s.Fault = nil
			if done, err := Run(t.Context(), s, name, now); !done || err != nil {
				t.Fatal(done, err)
			}
			recovered(t, s, rows)
		})
	}
}

type killed struct{}

func TestKillAtEveryStep(t *testing.T) {
	for i, step := range steps(t) {
		t.Run(fmt.Sprint(i, " ", step), func(t *testing.T) {
			s, rows, _ := torn(t)
			n := 0
			s.Fault = func(string) error {
				if n == i {
					panic(killed{})
				}
				n++
				return nil
			}
			func() {
				defer func() {
					if _, ok := recover().(killed); !ok {
						t.Fatal("not killed")
					}
				}()
				_, _ = Run(t.Context(), s, name, now)
			}()
			// The next start: finish the replacement, then recover.
			s.Fault = nil
			if err := s.Resume(); err != nil {
				t.Fatal(err)
			}
			if _, err := Run(t.Context(), s, name, now.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			recovered(t, s, rows)
		})
	}
}

func TestRefused(t *testing.T) {
	for label, spoil := range map[string]func(files map[string]string){
		"newer":   func(f map[string]string) { b := []byte(f[name]); b[63] = 9; f[name] = string(b) },
		"foreign": func(f map[string]string) { b := []byte(f[name]); b[68] ^= 1; f[name] = string(b) },
		"wal":     func(f map[string]string) { f[name+"-wal"] = "" },
		"damaged": func(f map[string]string) {
			// A journal SQLite cannot play, beside a database that is broken:
			// what comes out fails the check.
			f[name+"-journal"] = "not a journal"
			b := []byte(f[name])
			for i := 4096 + 8; i < 4096+600; i++ {
				b[i] = 0xff
			}
			f[name] = string(b)
		},
	} {
		t.Run(label, func(t *testing.T) {
			s, _, files := torn(t)
			spoil(files)
			for n, v := range files {
				put(t, filepath.Join(s.Dir, n), []byte(v))
			}
			done, err := Run(t.Context(), s, name, now)
			if done || err == nil {
				t.Fatal(done, err)
			}
			untouched(t, s, files)
			if len(sets(s)) != 0 {
				t.Fatal(sets(s))
			}
		})
	}
}

func TestKeepsThree(t *testing.T) {
	s, rows, files := torn(t)
	for i := range 5 {
		for n, v := range files {
			put(t, filepath.Join(s.Dir, n), []byte(v))
		}
		if done, err := Run(t.Context(), s, name, now.Add(time.Duration(i/2)*time.Second)); !done || err != nil {
			t.Fatal(done, err)
		}
		recovered(t, s, rows)
	}
	if got := sets(s); len(got) != Kept {
		t.Fatal(got)
	}
}

func TestFullDisk(t *testing.T) {
	testlimit.Run(t, func(t *testing.T, full func(uint64)) {
		s, rows, files := torn(t)
		full(8 << 10)
		done, err := Run(t.Context(), s, name, now)
		if done || err == nil {
			t.Fatal(done, err, rows)
		}
		untouched(t, s, files)
		if len(sets(s)) != 0 {
			t.Fatal(sets(s))
		}
	})
}
