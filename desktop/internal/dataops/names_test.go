package dataops

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/backup"
)

func namesOf(t *testing.T, category string) []byte {
	t.Helper()
	b, err := appnames.New().Categorize([]string{"old name"}, category).Encode()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A restore brings the backup's names, or none: no merge from before stays.
// What this program cannot read is copied aside first.
func TestRestoreAndTheNames(t *testing.T) {
	then, later := namesOf(t, "Study"), namesOf(t, "Work")
	for name, c := range map[string]struct {
		backed, current []byte
		aside           bool
	}{
		"old backup, merges made since": {nil, later, false},
		"backup with names, none now":   {then, nil, false},
		"backup with names, others now": {then, later, false},
		"a newer file now":              {nil, []byte(`{"version":2}`), true},
		"a damaged file now":            {then, []byte(`{`), true},
	} {
		t.Run(name, func(t *testing.T) {
			l := profile(t, 5)
			write := func(b []byte) {
				_ = os.Remove(l.Names)
				if b != nil {
					if err := os.WriteFile(l.Names, b, 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			write(c.backed)
			path := filepath.Join(t.TempDir(), "with"+backup.Extension)
			files := backup.Files{Database: l.DB, Settings: l.Settings, Categories: l.Categories, Names: l.Names, Look: l.Look}
			if _, err := backup.Write(t.Context(), path, files, time.Now()); err != nil {
				t.Fatal(err)
			}
			write(c.current)
			s := service(l, &direct{})
			st := inspect(t, s, path)
			if _, ok := s.Restore(st.Token); !ok {
				t.Fatal("not taken")
			}
			if got := wait(s); got.State != Done {
				t.Fatal(got)
			}
			now, err := os.ReadFile(l.Names)
			if c.backed == nil {
				if !os.IsNotExist(err) {
					t.Fatal("merges from before stay", string(now), err)
				}
			} else if !bytes.Equal(now, c.backed) {
				t.Fatal("not the backup's", string(now), err)
			}
			aside, _ := filepath.Glob(l.Names + ".bad-*")
			if c.aside != (len(aside) == 1) {
				t.Fatal("set aside:", aside)
			}
			if c.aside {
				if kept, _ := os.ReadFile(aside[0]); !bytes.Equal(kept, c.current) {
					t.Fatal("kept", string(kept))
				}
			}
			// The automatic backup of before has the names of before.
			if !c.aside && c.current != nil {
				auto, _ := filepath.Glob(filepath.Join(l.Backups, "auto-*"+backup.Extension))
				dir := t.TempDir()
				if len(auto) != 1 {
					t.Fatal(auto)
				}
				if _, err := backup.Extract(t.Context(), auto[0], dir); err != nil {
					t.Fatal(err)
				}
				if got, _ := os.ReadFile(filepath.Join(dir, backup.Names)); !bytes.Equal(got, c.current) {
					t.Fatal("safety backup", string(got))
				}
			}
		})
	}
}
