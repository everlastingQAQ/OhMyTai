package rest

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"modernc.org/libc"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
)

// Bytes the allocator holds, in use and only kept. It counts them for itself
// in every build.
func held() (live, kept int64) {
	allocatorMu.Lock()
	defer allocatorMu.Unlock()
	v := reflect.ValueOf(&allocator).Elem()
	return v.FieldByName("live").Int(), v.FieldByName("freedSize").Int()
}

func TestReleaseReachesSQLitesAllocator(t *testing.T) {
	tls := libc.NewTLS()
	defer tls.Close()
	var blocks []uintptr
	for range 32 {
		blocks = append(blocks, libc.Xmalloc(tls, 100<<10))
	}
	for _, p := range blocks {
		libc.Xfree(tls, p)
	}
	if _, kept := held(); kept < 1<<20 {
		t.Fatalf("kept %d: not the allocator that libc uses", kept)
	}
	Release(false)
	if _, kept := held(); kept != 0 {
		t.Fatalf("kept %d after Release", kept)
	}
}

// A lock that libc does not take would let a trim run into SQLite at work.
func TestTheLockIsTheOneLibcTakes(t *testing.T) {
	tls := libc.NewTLS()
	defer tls.Close()
	got := make(chan uintptr, 1)
	allocatorMu.Lock()
	go func() { got <- libc.Xmalloc(tls, 8) }()
	select {
	case <-got:
		allocatorMu.Unlock()
		t.Fatal("libc allocates without it")
	case <-time.After(100 * time.Millisecond):
		allocatorMu.Unlock()
	}
	libc.Xfree(tls, <-got)
}

func TestSmallPageCache(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow("PRAGMA cache_size").Scan(&n); err != nil || n != -512 {
		t.Fatal(n, err)
	}
}

func TestReopenedStoresLeaveNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	rules := activity.Rules{Apps: map[string]activity.Rule{"a": {Policy: activity.Standard}}}
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	cycle := func(n int) {
		st, err := activity.Open(path, rules)
		if err != nil {
			t.Fatal(err)
		}
		start := at.Add(time.Duration(n) * time.Minute)
		if err := st.Record(context.Background(), activity.Event{Start: start, End: start.Add(time.Minute), App: "a", State: activity.Active}); err != nil {
			t.Fatal(err)
		}
		if _, err := dayview.ReadDay(context.Background(), st, "2026-03-01", time.UTC); err != nil {
			t.Fatal(err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for n := range 5 {
		cycle(n)
	}
	Release(false)
	goroutines := runtime.NumGoroutine()
	live, _ := held()
	for n := range 50 {
		cycle(5 + n)
	}
	Release(false)
	for i := 0; i < 100 && runtime.NumGoroutine() > goroutines; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if now := runtime.NumGoroutine(); now > goroutines {
		t.Errorf("goroutines %d, were %d", now, goroutines)
	}
	// One open Store holds hundreds of KB; fifty left behind would be far more.
	if now, kept := held(); now > live+1<<20 || kept != 0 {
		t.Errorf("allocator holds %d and keeps %d, held %d", now, kept, live)
	}
}

func TestLaterRunsOnceAfterABurst(t *testing.T) {
	var runs atomic.Int32
	ran := make(chan struct{}, 8)
	l := New(200*time.Millisecond, func() { runs.Add(1); ran <- struct{}{} })
	for round := int32(1); round <= 2; round++ {
		for range 100 {
			l.Soon()
		}
		select {
		case <-ran:
		case <-time.After(5 * time.Second):
			t.Fatal("never ran")
		}
		time.Sleep(500 * time.Millisecond)
		if n := runs.Load(); n != round {
			t.Fatalf("ran %d times after %d bursts", n, round)
		}
	}
	l.Stop()
	l.Soon()
	time.Sleep(350 * time.Millisecond)
	if n := runs.Load(); n != 2 {
		t.Fatalf("ran after Stop: %d", n)
	}
}

func TestIdleTrimThresholdAndLifecycle(t *testing.T) {
	const threshold = 15 << 20
	var isIdle atomic.Bool
	var wsBytes atomic.Uint64
	var wsOK atomic.Bool
	var trims atomic.Int32
	trimmed := make(chan bool, 16)

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		IdleTrim(stop, 20*time.Millisecond, threshold,
			func() bool { return isIdle.Load() },
			func() (uint64, bool) { return wsBytes.Load(), wsOK.Load() },
			func(idle bool) {
				trims.Add(1)
				trimmed <- idle
			},
		)
	}()

	// 1. Window open (not idle) + above threshold -> must NOT trim.
	isIdle.Store(false)
	wsOK.Store(true)
	wsBytes.Store(threshold + 1<<20)
	time.Sleep(80 * time.Millisecond)
	if trims.Load() != 0 {
		t.Fatalf("trimmed while window open: %d", trims.Load())
	}

	// 2. Idle + at or below threshold -> must NOT trim.
	isIdle.Store(true)
	wsBytes.Store(threshold)
	time.Sleep(80 * time.Millisecond)
	if trims.Load() != 0 {
		t.Fatalf("trimmed at threshold: %d", trims.Load())
	}

	// 3. Idle + measurement failure -> must NOT trim or crash.
	wsOK.Store(false)
	wsBytes.Store(threshold + 5<<20)
	time.Sleep(80 * time.Millisecond)
	if trims.Load() != 0 {
		t.Fatalf("trimmed when measurement failed: %d", trims.Load())
	}

	// 4. Idle + above threshold -> MUST trim with idle=true.
	wsOK.Store(true)
	wsBytes.Store(threshold + 1)
	select {
	case got := <-trimmed:
		if !got {
			t.Fatal("expected idle=true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("did not trim when idle and above threshold")
	}

	// 5. Stop exits cleanly with no further trims.
	close(stop)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("IdleTrim did not stop")
	}
	afterStop := trims.Load()
	time.Sleep(80 * time.Millisecond)
	if trims.Load() != afterStop {
		t.Fatal("trimmed after stop")
	}
}
