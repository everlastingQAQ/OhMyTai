package activity

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testGate(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.sqlite")
	s, err := Open(path, Rules{Apps: map[string]Rule{"Editor": {}}})
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestWriterPriorityAndClose(t *testing.T) {
	s, path := testGate(t)
	ctx := t.Context()
	g := s.gate
	h, err := s.Writer()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Writer(); err != ErrBusy {
		t.Fatal("second writer", err)
	}
	if err := s.Record(ctx); err != ErrBusy {
		t.Fatal("bypassed writer", err)
	}
	if _, err = g.enter(ctx, "read", nil); err != nil {
		t.Fatal(err)
	}
	results := make(chan string, 9)
	for i := 0; i < 9; i++ {
		op := "read"
		var owner *WriteHandle
		if i == 8 {
			op = "details"
			owner = h
		}
		go func() {
			if _, e := g.enter(ctx, op, owner); e != nil {
				results <- e.Error()
				return
			}
			results <- op
			g.leave(unchanged, true)
		}()
	}
	for s.Activity().ReadersWaiting != 8 || s.Activity().WritersWaiting != 1 {
		runtime.Gosched()
	}
	short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if err = s.CloseContext(short); err != ErrBusy {
		t.Fatal(err)
	}
	g.leave(unchanged, true)
	if got := <-results; got != "details" {
		t.Fatal("reader overtook writer", got)
	}
	for range 8 {
		if got := <-results; got != "read" {
			t.Fatal(got)
		}
	}
	h.Release()
	if _, err = g.enter(ctx, "write", h); err != ErrClosed {
		t.Fatal(err)
	}
	if _, err = g.enter(ctx, "read", nil); err != nil {
		t.Fatal(err)
	}
	short, cancel = context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if err = s.CloseContext(short); err != ErrBusy {
		t.Fatal(err)
	}
	if _, err = s.ReadDay(ctx, time.Now()); err != ErrClosed {
		t.Fatal(err)
	}
	done := make(chan error, 8)
	for range 8 {
		go func() { done <- s.CloseContext(ctx) }()
	}
	g.leave(unchanged, true)
	for range 8 {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	if runtime.GOOS == "linux" {
		fds, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		for _, fd := range fds {
			target, _ := os.Readlink("/proc/self/fd/" + fd.Name())
			if strings.HasPrefix(target, path) {
				t.Error("still open")
			}
		}
	}
}
func TestVersionAtRead(t *testing.T) {
	s, _ := testGate(t)
	defer s.Close()
	at := time.Unix(10000, 0).UTC()
	for i := 0; i < 3; i++ {
		d, v, err := s.ReadDayVersioned(t.Context(), at)
		if err != nil || v != uint64(i) || d.Unified.TotalSeconds != int64(i) {
			t.Fatal(err, v, d)
		}
		if err = s.Record(t.Context(), Event{Start: at, End: at.Add(time.Second), App: "Editor", State: Active}); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Second)
	}
}
