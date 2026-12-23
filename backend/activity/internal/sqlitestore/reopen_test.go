package sqlitestore

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

func fileSet(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string][32]byte{}
	for _, e := range entries {
		m[e.Name()] = sha256.Sum256(contents(t, filepath.Join(dir, e.Name())))
	}
	return m
}
func checkReleased(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		return
	}
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range fds {
		name, _ := os.Readlink("/proc/self/fd/" + fd.Name())
		if strings.HasPrefix(name, dir+"/") {
			t.Error("candidate handle retained")
		}
	}
}

func TestReopenChecksIdentityWithoutPreparing(t *testing.T) {
	for _, variant := range []string{"success", "journal", "wal", "shm", "empty", "missing", "copy", "other", "legacy", "future", "header", "rules", "cancel", "late", "late-journal"} {
		t.Run(variant, func(t *testing.T) {
			if variant == "late" && runtime.GOOS == "windows" {
				t.Skip("identity handle denies renames on Windows")
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "database %23#test.db")
			d := openDB(t, path)
			write(t, d, active(5, 10))
			if err := d.Close(); err != nil {
				t.Fatal(err)
			}
			data := contents(t, path)
			move := func() {
				if err := os.Rename(path, path+".quarantine"); err != nil {
					t.Fatal(err)
				}
			}
			put := func(p string, b []byte) {
				if err := os.WriteFile(p, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			want := ErrReplaced
			switch variant {
			case "journal", "wal", "shm":
				put(path+"-"+variant, []byte("reserved"))
				want = ErrRecoveryNeeded
			case "late-journal":
				want = ErrRecoveryNeeded
			case "copy":
				move()
				put(path, data)
			case "other":
				move()
				if err := openDB(t, path).Close(); err != nil {
					t.Fatal(err)
				}
			case "empty":
				put(path, nil)
			case "missing":
				move()
			case "future":
				data[63] = 2
				put(path, data)
			case "header":
				data[18] = 2
				put(path, data)
			case "legacy":
				move()
				put(path, contents(t, syntheticDB(t, legacySchema)))
			case "success":
				want = nil
			case "cancel":
				want = ErrBusy
			}
			before := fileSet(t, dir)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			next, err := d.Reopen(ctx, func() bool {
				calls++
				switch variant {
				case "late-journal":
					put(path+"-journal", []byte("protected"))
					before = fileSet(t, dir)
				case "late":
					move()
					put(path, data)
					before = fileSet(t, dir)
				case "cancel":
					cancel()
				}
				return variant != "rules"
			})
			if err != want {
				t.Fatalf("got %v, want %v", err, want)
			}
			switch variant {
			case "rules", "cancel", "late", "late-journal", "success":
				if calls != 1 {
					t.Fatal("missed candidate")
				}
			default:
				if calls != 0 {
					t.Fatal("opened rejected file")
				}
			}
			if next != nil {
				if want != nil {
					t.Fatal("unexpected candidate")
				}
				assertRows(t, next, active(5, 10))
				if err := next.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if !reflect.DeepEqual(before, fileSet(t, dir)) {
				t.Fatal("changed protected files")
			}
			checkReleased(t, dir)
		})
	}
}

func TestBusyThenReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locked.db")
	d := openDB(t, path)
	lock := openDB(t, path)
	if _, err := lock.db.Exec("BEGIN;SELECT * FROM spans"); err != nil {
		t.Fatal(err)
	}
	writeBatch := func(d *DB) (Attempt, error) {
		return d.Try(t.Context(), func(e record.Editor) error {
			return e.Replace(t.Context(), record.Change{Put: []span.Span{active(1, 3)}})
		}, false)
	}
	if a, err := writeBatch(d); err != ErrBusy || a.Outcome != RollbackFailed {
		t.Fatal(a, err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := d.Reopen(t.Context(), func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if _, err := lock.db.Exec("ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if a, err := writeBatch(next); err != nil || a.Outcome != Committed {
		t.Fatal(a, err)
	}
	assertRows(t, next, active(1, 3))
}
