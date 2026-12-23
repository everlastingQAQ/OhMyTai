// Package rest keeps the background small. Long reads, a reopened Store and
// the window leave memory behind that nothing uses any more; it is handed
// back once, when the work is over. Nothing here runs while nothing happens.
package rest

import (
	"context"
	"runtime/debug"
	"sync"
	"time"

	"modernc.org/sqlite"
)

// SQLite's default page cache of 2 MB takes twice that from its allocator and
// stays full as long as the Store is open. The system caches the file too.
func init() {
	sqlite.RegisterConnectionHook(func(c sqlite.ExecQuerierContext, _ string) error {
		_, err := c.ExecContext(context.Background(), "PRAGMA cache_size=-512", nil)
		return err
	})
}

// Release returns the free pages of the Go heap and those SQLite's allocator
// keeps for reuse, which the collector does not see. An idle program will
// not touch much of the rest for a long time either: it leaves the working
// set, and what is still needed comes back with its next use.
func Release(idle bool) {
	trimSQLite()
	debug.FreeOSMemory()
	if idle {
		trimWorkingSet()
	}
}

const (
	// DefaultIdleInterval is how often the idle background checks its own
	// private working set when no UI window is connected.
	DefaultIdleInterval = 20 * time.Minute
	// DefaultIdleThreshold trims only when private working set exceeds 15 MiB.
	DefaultIdleThreshold uint64 = 15 << 20
)

// IdleTrim periodically checks the process's private working set while idle
// (no connected UI window) and calls release(true) only when it exceeds
// threshold. It exits cleanly when stop is closed.
func IdleTrim(stop <-chan struct{}, interval time.Duration, threshold uint64, idle func() bool, measure func() (uint64, bool), release func(bool)) {
	if interval <= 0 || threshold == 0 || idle == nil || measure == nil || release == nil {
		return
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			if !idle() {
				continue
			}
			ws, ok := measure()
			if !ok || ws <= threshold {
				continue
			}
			release(true)
		}
	}
}

// Later runs a function once, a delay after the last call of Soon.
type Later struct {
	mu      sync.Mutex
	t       *time.Timer
	delay   time.Duration
	f       func()
	stopped bool
}

func New(delay time.Duration, f func()) *Later { return &Later{delay: delay, f: f} }

func (l *Later) Soon() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return
	}
	if l.t == nil {
		l.t = time.AfterFunc(l.delay, l.f)
	} else {
		l.t.Reset(l.delay)
	}
}

// Stop cancels any pending run and prevents future calls to Soon from arming
// a new timer.
func (l *Later) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopped = true
	if l.t != nil {
		l.t.Stop()
		l.t = nil
	}
}
