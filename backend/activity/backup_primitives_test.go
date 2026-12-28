package activity_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/backend/activity"
)

var copyRules = activity.Rules{Apps: map[string]activity.Rule{"Editor": {}}}

func recorded(t *testing.T, path string, n int) *activity.Store {
	t.Helper()
	s, err := activity.Open(path, copyRules)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	// Gaps keep the rows apart.
	var batch []activity.Event
	for i := range n {
		at := start.Add(time.Duration(i) * 20 * time.Second)
		batch = append(batch, activity.Event{Start: at, End: at.Add(10 * time.Second), App: "Editor", State: activity.Active})
		if len(batch) == 500 || i == n-1 {
			if err := s.Record(t.Context(), batch...); err != nil {
				t.Fatal(err)
			}
			batch = batch[:0]
		}
	}
	return s
}

func rows(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var out string
	if err := db.QueryRow(`SELECT count(*) || ' ' || coalesce(sum(start_s), 0) || ' ' || coalesce(sum(end_s), 0) || ' ' ||
		(SELECT application_id FROM pragma_application_id) || ' ' || (SELECT user_version FROM pragma_user_version) FROM spans`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSnapshot(t *testing.T) {
	dir := t.TempDir()
	db, copied := filepath.Join(dir, "live.db"), filepath.Join(dir, "copy.db")
	s := recorded(t, db, 1200)
	if err := s.Snapshot(t.Context(), copied); err != nil {
		t.Fatal(err)
	}
	got, err := activity.Inspect(t.Context(), copied)
	if err != nil || got.Rows != 1200 || got.First.Month() != time.March || !got.Last.After(got.First) {
		t.Fatal(got, err)
	}
	if a, b := rows(t, db), rows(t, copied); a != b {
		t.Fatal(a, b)
	}
	// An existing file is never written over, and the store stays usable.
	if err := s.Snapshot(t.Context(), copied); err == nil {
		t.Fatal("wrote over a file")
	}
	if err := s.Snapshot(t.Context(), filepath.Join(dir, "none", "copy.db")); err == nil {
		t.Fatal("wrote into a missing directory")
	}
	if err := s.Record(t.Context(), activity.Event{Start: time.Unix(1, 0), End: time.Unix(5, 0), App: "Editor", State: activity.Active}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	closed := filepath.Join(dir, "closed.db")
	if err := activity.SnapshotFile(db, closed); err != nil {
		t.Fatal(err)
	}
	if a, b := rows(t, db), rows(t, closed); a != b {
		t.Fatal(a, b)
	}
}

func TestSnapshotWhileWriting(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "live.db")
	s := recorded(t, db, 3000)
	w, err := s.Writer()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Release()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		at := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
		for i := 0; ctx.Err() == nil; i++ {
			from := at.Add(time.Duration(i) * 10 * time.Second)
			if err := s.Record(context.Background(), activity.Event{Start: from, End: from.Add(5 * time.Second), App: "Editor", State: activity.Active}); err != nil && !errors.Is(err, activity.ErrBusy) {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for i := range 20 {
		copied := filepath.Join(dir, fmt.Sprintf("copy%d.db", i))
		if err := s.Snapshot(t.Context(), copied); err != nil {
			t.Fatal(err)
		}
		if got, err := activity.Inspect(t.Context(), copied); err != nil || got.Rows < 3000 {
			t.Fatal(got, err)
		}
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// pair copies the database and journal as a power cut in the middle of a
// commit would leave them: pages already written over, journal not deleted.
func interrupted(t *testing.T, dir string) (string, string) {
	t.Helper()
	db := filepath.Join(dir, "live.db")
	s := recorded(t, db, 2000)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before := rows(t, db)
	raw, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	if _, err := raw.Exec("PRAGMA cache_size=1; BEGIN; DELETE FROM spans WHERE start_s % 3 = 0; UPDATE spans SET end_s = end_s + 1"); err != nil {
		t.Fatal(err)
	}
	torn := filepath.Join(dir, "torn.db")
	for _, suffix := range []string{"", "-journal"} {
		b, err := os.ReadFile(db + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(torn+suffix, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.Exec("ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	return torn, before
}

func TestRecover(t *testing.T) {
	torn, before := interrupted(t, t.TempDir())
	// Without the journal the file really is broken or changed: the journal
	// is what recovery is about.
	alone := torn + ".alone"
	b, err := os.ReadFile(torn)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(alone, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := activity.Inspect(t.Context(), alone); err == nil && rows(t, alone) == before {
		t.Fatal("the copy was not torn")
	}
	if ok, err := activity.Interrupted(torn); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := activity.Open(torn, copyRules); !errors.Is(err, activity.ErrIncompatible) {
		t.Fatal(err)
	}
	if _, err := activity.Inspect(t.Context(), torn); !errors.Is(err, activity.ErrRecoveryNeeded) {
		t.Fatal(err)
	}
	got, err := activity.Recover(t.Context(), torn)
	if err != nil || got.Rows != 2000 {
		t.Fatal(got, err)
	}
	if after := rows(t, torn); after != before {
		t.Fatal(before, after)
	}
	if _, err := os.Lstat(torn + "-journal"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("journal left", err)
	}
	if ok, err := activity.Interrupted(torn); ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestRecoveryRefused(t *testing.T) {
	for name, spoil := range map[string]func(h []byte){
		"foreign":   func(h []byte) { h[68] ^= 1 },
		"newer":     func(h []byte) { h[63] = 2 },
		"wal":       func(h []byte) { h[18], h[19] = 2, 2 },
		"no header": func(h []byte) { h[0] = 'x' },
	} {
		t.Run(name, func(t *testing.T) {
			torn, _ := interrupted(t, t.TempDir())
			b, err := os.ReadFile(torn)
			if err != nil {
				t.Fatal(err)
			}
			spoil(b)
			if err := os.WriteFile(torn, b, 0o600); err != nil {
				t.Fatal(err)
			}
			journal, _ := os.ReadFile(torn + "-journal")
			if ok, err := activity.Interrupted(torn); ok || err == nil {
				t.Fatal(ok, err)
			}
			if _, err := activity.Recover(t.Context(), torn); err == nil {
				t.Fatal("recovered")
			}
			now, _ := os.ReadFile(torn)
			log, _ := os.ReadFile(torn + "-journal")
			if string(now) != string(b) || string(log) != string(journal) {
				t.Fatal("touched what it refused")
			}
		})
	}
	torn, _ := interrupted(t, t.TempDir())
	if err := os.WriteFile(torn+"-wal", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := activity.Interrupted(torn); ok || !errors.Is(err, activity.ErrIncompatible) {
		t.Fatal(ok, err)
	}
}

func TestInspectRejects(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "live.db")
	s := recorded(t, db, 3000)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, content []byte, want error) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := activity.Inspect(t.Context(), path); !errors.Is(err, want) {
			t.Fatal(name, err)
		}
		if after, _ := os.ReadFile(path); string(after) != string(content) {
			t.Fatal(name, "written to")
		}
	}
	change := func(edit func([]byte)) []byte {
		b := append([]byte(nil), good...)
		edit(b)
		return b
	}
	check("truncated", good[:len(good)/2], activity.ErrIncompatible)
	check("short", good[:50], activity.ErrIncompatible)
	check("empty-file", nil, activity.ErrIncompatible)
	check("text", []byte(fmt.Sprintf("%0200d", 1)), activity.ErrIncompatible)
	check("foreign", change(func(b []byte) { b[68] ^= 1 }), activity.ErrIncompatible)
	check("newer", change(func(b []byte) { b[63] = 2 }), activity.ErrNewer)
	check("garbled", change(func(b []byte) {
		for i := 4096 + 8; i < 4096+600; i++ {
			b[i] = 0xff
		}
	}), activity.ErrIncompatible)

	overlap := filepath.Join(dir, "overlap")
	if err := os.WriteFile(overlap, good, 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", overlap)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec("UPDATE spans SET end_s = end_s + 3600 WHERE start_s = (SELECT min(start_s) FROM spans)")
	raw.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := activity.Inspect(t.Context(), overlap); !errors.Is(err, activity.ErrIncompatible) {
		t.Fatal("overlap", err)
	}

	blank := filepath.Join(dir, "blank.db")
	empty, err := activity.Open(blank, copyRules)
	if err != nil {
		t.Fatal(err)
	}
	if err := empty.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := activity.Inspect(t.Context(), blank); err != nil || got.Rows != 0 || !got.First.IsZero() {
		t.Fatal(got, err)
	}
}
