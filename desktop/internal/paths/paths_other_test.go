//go:build !windows

package paths

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConcurrentDirectories(t *testing.T) {
	l := In(filepath.Join(t.TempDir(), "private"))
	result := make(chan error, 16)
	for range cap(result) {
		go func() { result <- Ensure(l, "") }()
	}
	for range cap(result) {
		if err := <-result; err != nil {
			t.Fatal(err)
		}
	}
	if err := VerifyData(l, "", "test.log"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../test.log", "", "..", "."} {
		if VerifyData(l, "", name) == nil {
			t.Fatal("log escaped", name)
		}
	}
	bad := l
	bad.WebView2 = filepath.Dir(l.Dir)
	if _, err := HoldUI(bad, ""); err == nil {
		t.Fatal("unrelated profile accepted")
	}
	if _, err := HoldRoot(In("relative"), ""); err == nil {
		t.Fatal("relative base accepted")
	}
}

func TestRejectDirectoryRedirection(t *testing.T) {
	for _, part := range []string{"parent", "root", "logs", "state", "WebView2"} {
		t.Run(part, func(t *testing.T) {
			base, target := t.TempDir(), t.TempDir()
			l := In(filepath.Join(base, "app"))
			path := l.Dir
			switch part {
			case "parent":
				path = filepath.Join(base, "parent")
				l = In(filepath.Join(path, "app"))
			case "root":
			default:
				if err := os.Mkdir(l.Dir, 0700); err != nil {
					t.Fatal(err)
				}
				path = filepath.Join(l.Dir, part)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
			if err := Ensure(l, ""); !errors.Is(err, ErrUnsafe) {
				t.Fatal(err)
			}
			if part == "WebView2" || part == "root" || part == "parent" {
				if _, err := HoldUI(l, ""); !errors.Is(err, ErrUnsafe) {
					t.Fatal("profile accepted", err)
				}
			}
			if files, err := os.ReadDir(target); err != nil || len(files) > 0 {
				t.Fatalf("wrote through redirected directory: %d %v", len(files), err)
			}
		})
	}
}

func TestRejectExistingLinksBeforeDataAccess(t *testing.T) {
	for _, file := range []string{"ohmytai.db", "ohmytai.db-journal", "ohmytai.db-wal", "ohmytai.db-shm", "settings.json", "categories.json", "state/running.json", "state/last-exit.json", "logs/test.log", "logs/test.log.1"} {
		t.Run(file, func(t *testing.T) {
			l := In(filepath.Join(t.TempDir(), "app"))
			if err := Ensure(l, ""); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(t.TempDir(), "unrelated")
			if err := os.WriteFile(target, []byte("intact"), 0600); err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(l.Dir, file)
			if err := os.Symlink(target, name); err != nil {
				t.Fatal(err)
			}
			if err := VerifyData(l, "", "test.log"); !errors.Is(err, ErrUnsafe) {
				t.Fatal(err)
			}
			if f, err := OpenLog(name, ""); err == nil {
				f.Close()
				t.Fatal("open through link")
			}
			// The window only checks the profile and root. An unreadable
			// database must not prevent displaying a safe status page.
			done, err := HoldUI(l, "")
			if err != nil {
				t.Fatal(err)
			}
			done()
			if b, err := os.ReadFile(target); err != nil || string(b) != "intact" {
				t.Fatal("unrelated file changed", err)
			}
		})
	}
}

func TestPrivateIconPathsAndFiles(t *testing.T) {
	base := t.TempDir()
	l := In(filepath.Join(base, "app"))
	if err := Ensure(l, ""); err != nil {
		t.Fatal(err)
	}
	// HoldExistingIcons must not create icons/ when absent.
	if done, ok, err := HoldExistingIcons(l, ""); err != nil || ok || done != nil {
		t.Fatalf("absent icons: done=%v ok=%v err=%v", done != nil, ok, err)
	}
	if _, err := os.Lstat(l.Icons); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("icons created unexpectedly: %v", err)
	}
	done, err := HoldIcons(l, "")
	if err != nil {
		t.Fatal(err)
	}
	done()
	// Normal read + touch + remove.
	good := []byte("hello-icon")
	if err := os.WriteFile(filepath.Join(l.Icons, "a.png"), good, 0600); err != nil {
		t.Fatal(err)
	}
	got, _, err := ReadPrivateFile(l.Icons, "a.png", "", 64)
	if err != nil || !bytes.Equal(got, good) {
		t.Fatalf("read good: got=%q err=%v", got, err)
	}
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := TouchPrivateFile(l.Icons, "a.png", "", old); err != nil {
		t.Fatal(err)
	}
	_, mt, err := ReadPrivateFile(l.Icons, "a.png", "", 64)
	if err != nil || mt.Sub(old).Abs() > 2*time.Second {
		t.Fatalf("touch mtime: got=%v want=%v err=%v", mt, old, err)
	}
	// Oversized file returns ErrTooLarge.
	if err := os.WriteFile(filepath.Join(l.Icons, "big.png"), bytes.Repeat([]byte("x"), 100), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadPrivateFile(l.Icons, "big.png", "", 64); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized err=%v", err)
	}
	// Symlink file rejected without reading target.
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(l.Icons, "link.png")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadPrivateFile(l.Icons, "link.png", "", 64); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("symlink read err=%v", err)
	}
	if err := VerifyExistingFile(l.Icons, "link.png", ""); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("symlink verify err=%v", err)
	}
	if err := RemovePrivateFile(l.Icons, "link.png", ""); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("symlink remove err=%v", err)
	}
	// Path traversal rejected.
	for _, bad := range []string{"", ".", "..", "../settings.json", "sub/a.png", `sub\a.png`} {
		if _, _, err := ReadPrivateFile(l.Icons, bad, "", 64); !errors.Is(err, ErrUnsafe) {
			t.Fatalf("bad name %q err=%v", bad, err)
		}
	}
	// Symlinked icons directory fails HoldIcons/HoldExistingIcons, NOT HoldData.
	l2 := In(filepath.Join(t.TempDir(), "app2"))
	if err := Ensure(l2, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), l2.Icons); err != nil {
		t.Fatal(err)
	}
	if _, err := HoldIcons(l2, ""); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("symlinked icons dir accepted: %v", err)
	}
	if _, ok, err := HoldExistingIcons(l2, ""); !ok || !errors.Is(err, ErrUnsafe) {
		t.Fatalf("symlinked existing icons dir: ok=%v err=%v", ok, err)
	}
	// Core HoldData still succeeds so icon dir damage never causes storage_error.
	rel, err := HoldData(l2, "")
	if err != nil {
		t.Fatalf("HoldData failed due to icons symlink: %v", err)
	}
	rel()
}

// previous-exit.json is only ever renamed onto, never read: whatever stands
// there must not stop recording.
func TestPreviousExitRecordIsNotPartOfTheDataCheck(t *testing.T) {
	l := In(filepath.Join(t.TempDir(), "private"))
	if err := errors.Join(Ensure(l, ""), os.MkdirAll(filepath.Join(l.State, "previous-exit.json", "held"), 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := VerifyData(l, "", "test.log"); err != nil {
		t.Fatal(err)
	}
}
