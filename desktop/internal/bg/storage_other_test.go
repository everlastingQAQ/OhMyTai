//go:build !windows

package bg

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ohmytai/desktop/internal/instance"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/supervisor"
)

func TestLogGuardAndRotation(t *testing.T) {
	l := new(logger)
	name := filepath.Join(t.TempDir(), "test.log")
	l.printf("early")
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("early log", err)
	}
	if err := os.WriteFile(name, make([]byte, (1<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if err := l.enable(name, ""); err != nil {
		t.Fatal(err)
	}
	l.printf("event count=%d", 2)
	l.close()
	l.printf("late")
	b, err := os.ReadFile(name)
	if err != nil || strings.Count(string(b), "\n") != 2 || !strings.Contains(string(b), "event count=2") {
		t.Fatal(string(b), err)
	}
	if st, err := os.Stat(name + ".1"); err != nil || st.Size() != 1<<20+1 {
		t.Fatal("backup", err)
	}
}

func TestStandbyNeverOpensLog(t *testing.T) {
	dir := t.TempDir()
	l := paths.In(dir)
	release, err := instance.Lock(l.Lock)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	w := launch(t, dir, false)
	h := <-w.host
	waitPhase(t, h, supervisor.Standby)
	h.log.printf("not-owner")
	h.Sup.Stop()
	if code := <-w.code; code != 0 {
		t.Fatal(code)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "instance.lock" {
		t.Fatal("standby created data", entries, err)
	}
}

func TestUnverifiedStorageStopsBeforeSettingsAndLogs(t *testing.T) {
	for _, file := range []string{"instance.lock", "ohmytai.db", "state/last-exit.json", "logs/background-1.log", "WebView2"} {
		t.Run(file, func(t *testing.T) {
			dir := t.TempDir()
			l := paths.In(dir)
			path := filepath.Join(dir, file)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(t.TempDir(), "intact")
			if err := os.WriteFile(target, []byte("intact"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(l.Settings, []byte("invalid"), 0600); err != nil {
				t.Fatal(err)
			}
			w := launch(t, dir, false)
			h := <-w.host
			st := waitPhase(t, h, supervisor.StorageError)
			h.log.printf("not-verified")
			h.Sup.Stop()
			<-w.code
			if st.Consent || st.Apps != 0 || st.StoreGen != 0 || st.Code != "datadir" && st.Code != "lock" {
				t.Fatal(st)
			}
			for _, pair := range [][2]string{{target, "intact"}, {l.Settings, "invalid"}} {
				if b, err := os.ReadFile(pair[0]); err != nil || string(b) != pair[1] {
					t.Fatal("touched file", err)
				}
			}
			if _, err := os.Lstat(filepath.Join(l.State, "running.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("wrote marker", err)
			}
			logs, err := os.ReadDir(l.Logs)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			for _, log := range logs {
				if log.Type()&os.ModeSymlink == 0 {
					t.Fatal("unexpected log", log.Name())
				}
			}
		})
	}
}
