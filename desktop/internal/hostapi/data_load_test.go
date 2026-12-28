package hostapi

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/backup"
	"ohmytai/desktop/internal/dataops"
	"ohmytai/desktop/internal/supervisor"
)

// Backups taken while the source delivers: recording goes on, loses nothing,
// and every backup is whole.
func TestBackupWhileRecording(t *testing.T) {
	l := open(t, t.TempDir(), setup{consented: true, before: func(dir string) {
		record(t, filepath.Join(dir, "ohmytai.db"), use("Editor", day, 10*time.Minute))
	}})
	l.waitPhase(supervisor.Recording)
	const samples = 900
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		for i := range samples {
			l.feed.in <- idleSample(at, i)
			if i%10 == 0 {
				time.Sleep(time.Millisecond)
			}
		}
	}()
	var files []string
	for done := false; !done; {
		select {
		case <-sent:
			done = true
		default:
		}
		file := filepath.Join(l.out, strconv.Itoa(len(files))+backup.Extension)
		l.done("data.backup", map[string]any{"path": file})
		files = append(files, file)
	}
	rows := 0
	for _, file := range files {
		found := l.done("data.inspect", map[string]any{"path": file})
		if found.From == "" {
			t.Fatal(file, found)
		}
		n := strings.Count(dump(t, filepath.Join(l.layout.Dir, "transfer", "restore", backup.Database)), "\n")
		if n < rows {
			t.Fatal("a later backup holds less", n, rows)
		}
		rows = n
	}
	// The samples did arrive: all but the last unfinished batch is stored.
	for end := time.Now().Add(5 * time.Second); l.sup.Status().Write.Committed < samples-30; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%+v", l.sup.Status().Write)
		}
	}
	st := l.sup.Status()
	if st.Phase != supervisor.Recording || !st.Write.OK || st.Write.Lost != 0 || len(files) < 2 {
		t.Fatal(st, len(files))
	}
	t.Logf("%d backups while %d samples arrived", len(files), samples)
}

// A place that cannot be written is told as such, and nothing is left there.
func TestTargetThatCannotBeWritten(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a directory that refuses writes")
	}
	l := open(t, t.TempDir(), setup{consented: true})
	l.waitPhase(supervisor.Recording)
	if err := os.Chmod(l.out, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(l.out, 0o700)
	for method, params := range map[string]map[string]any{
		"data.backup": {"path": filepath.Join(l.out, "x"+backup.Extension)},
		"data.export": {"path": filepath.Join(l.out, "x.csv"), "kind": "daily", "from": "2026-03-10", "to": "2026-03-10"},
	} {
		if st := l.job(method, params); st.State != dataops.Failed || st.Code != "locked" {
			t.Fatal(method, st)
		}
	}
	if left, _ := os.ReadDir(l.out); len(left) != 0 {
		t.Fatal(left)
	}
}

// memory is the resident set of the process and its peak since the last reset,
// in MiB, on Linux.
func memory(t *testing.T) (now, peak int) {
	t.Helper()
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Skip(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		n, _ := strconv.Atoi(f[1])
		switch f[0] {
		case "VmRSS:":
			now = n / 1024
		case "VmHWM:":
			peak = n / 1024
		}
	}
	return now, peak
}

// The time and memory each job takes on years of records. It builds a large
// database, so it runs only when asked: OHMYTAI_LARGE=<rows> go test -run Large -v.
func TestLargeDatabase(t *testing.T) {
	rows, _ := strconv.Atoi(os.Getenv("OHMYTAI_LARGE"))
	if rows <= 0 {
		t.Skip("set OHMYTAI_LARGE to the number of rows")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "ohmytai.db")
	// The first row through the Store, which makes the file; the rest as it
	// would have written them, but in one transaction.
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	record(t, path, use("Editor", start, 20*time.Second))
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO spans SELECT start_s + i * 60, end_s + i * 60, kind, CASE i % 2 WHEN 0 THEN 'Editor' ELSE 'Chat' END, domain, category, stop_reason FROM spans, n`, rows-1); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := activity.Inspect(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	last := start.Add(time.Duration(rows) * time.Minute)

	l := open(t, dir, setup{consented: true})
	l.waitPhase(supervisor.Recording)
	measure := func(name string, run func()) {
		t.Helper()
		runtime.GC()
		debug.FreeOSMemory()
		if err := os.WriteFile("/proc/self/clear_refs", []byte("5"), 0); err != nil {
			t.Skip(err)
		}
		before, _ := memory(t)
		began := time.Now()
		run()
		took := time.Since(began)
		_, peak := memory(t)
		runtime.GC()
		debug.FreeOSMemory()
		after, _ := memory(t)
		t.Logf("%-8s %8s  resident %d MiB before, %d MiB at most, %d MiB after", name, took.Round(time.Millisecond), before, peak, after)
	}
	long := func(method string, params map[string]any) dataops.Status {
		t.Helper()
		if _, e := l.page.call(t, method, params); e != nil {
			t.Fatal(method, e)
		}
		for end := time.Now().Add(20 * time.Minute); ; {
			st := l.jobs.Status()
			if st.State != dataops.Running {
				if st.State != dataops.Done {
					t.Fatal(method, st)
				}
				return st
			}
			if time.Now().After(end) {
				t.Fatal(method, "still running")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	file := filepath.Join(l.out, "large"+backup.Extension)
	measure("backup", func() { long("data.backup", map[string]any{"path": file}) })
	var token string
	measure("inspect", func() { token = long("data.inspect", map[string]any{"path": file}).Token })
	measure("restore", func() { long("data.restore", map[string]any{"token": token}) })
	l.waitPhase(supervisor.Recording)
	month := map[string]any{"kind": "intervals", "from": last.AddDate(0, 0, -29).Format(time.DateOnly), "to": last.Format(time.DateOnly), "path": filepath.Join(l.out, "month.csv")}
	measure("csv 30d", func() { long("data.export", month) })
	all := map[string]any{"kind": "daily", "from": start.Format(time.DateOnly), "to": last.Format(time.DateOnly), "path": filepath.Join(l.out, "all.csv")}
	measure("csv all", func() { long("data.export", all) })
	packed, _ := os.Stat(file)
	t.Logf("%d rows, database %d MiB, backup %d MiB", rows, info.Size()>>20, packed.Size()>>20)
}
