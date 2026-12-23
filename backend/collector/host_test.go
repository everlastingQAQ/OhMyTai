package collector_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
)

// Host contract fixture only. A revision is scoped to one connection to
// the owning process, one calendar date and one set of timezone rules.
type reportKey struct {
	date string
	zone *time.Location
}
type reportResult struct {
	key     reportKey
	data    dayview.Day
	version uint64
}
type hostFixture struct {
	db            *activity.Store
	ctx           context.Context
	cancel        context.CancelFunc
	slots, reader chan struct{}
	mu            sync.Mutex
	wg            sync.WaitGroup
	closed        bool
	latest        map[reportKey]uint64
	windows       map[reportKey][]dayview.Segment
	displayed     map[reportKey]reportResult
	reads         int
}

func newHost(s *activity.Store) *hostFixture {
	ctx, cancel := context.WithCancel(context.Background())
	return &hostFixture{
		db: s, ctx: ctx, cancel: cancel, slots: make(chan struct{}, 9), reader: make(chan struct{}, 1),
		latest: make(map[reportKey]uint64), windows: make(map[reportKey][]dayview.Segment),
		displayed: make(map[reportKey]reportResult),
	}
}

func (f *hostFixture) read(key reportKey) (reportResult, error) {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return reportResult{}, activity.ErrClosed
	}
	select {
	case f.slots <- struct{}{}:
	default:
		f.mu.Unlock()
		return reportResult{}, activity.ErrBusy
	}
	f.wg.Add(1)
	f.mu.Unlock()
	defer f.wg.Done()
	defer func() { <-f.slots }()
	ctx, cancel := context.WithTimeout(f.ctx, time.Second)
	defer cancel()
	select {
	case f.reader <- struct{}{}:
	case <-ctx.Done():
		return reportResult{}, activity.ErrBusy
	}
	defer func() { <-f.reader }()
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return reportResult{}, activity.ErrClosed
	}
	f.reads++
	if _, ok := f.latest[key]; !ok {
		f.latest[key] = 0
	}
	f.mu.Unlock()
	d, v, err := dayview.ReadDayVersioned(ctx, f.db, key.date, key.zone)
	if err == nil {
		f.mu.Lock()
		f.windows[key] = slices.Clone(d.Zone)
		f.mu.Unlock()
	}
	return reportResult{key, d, v}, err
}

// A backward clock change can split one date into disjoint UTC windows.
// While the first read is in flight there is no clock yet, so invalidate
// conservatively even if the notification might concern a different date.
func intersectsDay(windows []dayview.Segment, c collector.Change) bool {
	if !c.Start.Before(c.End) {
		return false
	}
	for _, w := range windows {
		if c.Start.Before(time.Unix(w.End, 0)) && time.Unix(w.Start, 0).Before(c.End) {
			return true
		}
	}
	return len(windows) == 0
}

func (f *hostFixture) notify(c collector.Change) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for key, v := range f.latest {
		if intersectsDay(f.windows[key], c) {
			f.latest[key] = max(v, c.DataVersion)
		}
	}
}

// Return true only when a stale response requires a retry. A newer result
// can beat its own notification, in which case the page is already current.
func (f *hostFixture) deliver(r reportResult) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	k := r.key
	if r.version < f.latest[k] {
		d, ok := f.displayed[k]
		return !ok || d.version < f.latest[k]
	}
	f.latest[k] = r.version
	f.displayed[k] = r
	return false
}

func (f *hostFixture) closeWindow() {
	f.mu.Lock()
	f.closed = true
	f.cancel()
	f.mu.Unlock()
	f.wg.Wait()
}

type exitRecord struct {
	code     int
	released bool
	faults   []collector.Fault
}

func exitResult(write, closeErr error, faults []collector.Fault) exitRecord {
	out := exitRecord{faults: faults}
	switch closeErr {
	case activity.ErrBusy:
		out.code = -1 // still waiting
	case nil:
		out.released = true
		if write == collector.ErrWrite {
			out.code = 10
		} else if write == collector.ErrSource {
			out.code = 11
		}
	default:
		out.faults = append(out.faults, collector.Fault{Kind: "CloseFailed"})
		out.code = 12
	}
	return out
}

func (f *hostFixture) exit(session *collector.Session) exitRecord {
	// Request a stop before joining either the source or UI reads.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = session.StopContext(ctx)
	f.closeWindow()
	write := session.Wait()
	return exitResult(write, f.db.CloseContext(context.Background()), session.Faults())
}

func banner(s collector.WriteState, now time.Time) bool {
	if s.Full || s.LostConfirmed != 0 || s.Unconfirmed != 0 {
		return true
	}
	switch s.State {
	case "failed", "verifying", "full":
		return true
	case "stalled", "delayed", "retrying":
		return now.Sub(s.LastCommit) >= 30*time.Second
	}
	return false
}

func TestHostVersionsAcrossMidnight(t *testing.T) {
	for _, notifyFirst := range []bool{false, true} {
		s := open(t, ":memory:", rules())
		host := newHost(s)
		at := time.Date(2026, 12, 1, 23, 56, 59, 0, time.UTC)
		c := replay(t, s, at, 300, func(i int, p *observe.Sample) {
			if i > 0 {
				p.Input = 100000
			}
		})
		keys := []reportKey{{"2026-12-01", time.UTC}, {"2026-12-02", time.UTC}}
		get := func(k reportKey) reportResult {
			r, err := host.read(k)
			if err != nil || r.data.Version != 2 {
				t.Fatal(err, r)
			}
			return r
		}
		old := []reportResult{get(keys[0]), get(keys[1])}
		if old[0].data.Snapshot.Unified.TotalSeconds != 181 || old[1].data.Snapshot.Unified.TotalSeconds != 119 {
			t.Fatal(old)
		}
		// A late idle second deducts both dates. Hold the completed responses
		// outside the read gate to simulate delayed delivery.
		late := at.Add(300 * time.Second)
		session, err := collector.StartSource(t.Context(), s, source(func(_ context.Context, k observe.Sink) error {
			for i := 300; i <= 301; i++ {
				p := sample(at, i)
				p.Input = 100000
				k.Submit(k.Gate(), p)
			}
			return nil
		}), false)
		if err != nil || session.Wait() != nil {
			t.Fatal(err)
		}
		next := <-session.Changes()
		if next.DataVersion <= c.DataVersion || next.Start.After(late.Add(-300*time.Second)) || next.End.Before(late.Add(301*time.Second)) {
			t.Fatal(next)
		}
		if notifyFirst {
			host.notify(next)
		}
		for i, k := range keys {
			if notifyFirst {
				if !host.deliver(old[i]) {
					t.Fatal("missing refresh")
				}
				if _, ok := host.displayed[k]; ok {
					t.Fatal("accepted stale response")
				}
				host.deliver(get(k))
			} else {
				host.deliver(get(k))
				if host.deliver(old[i]) {
					t.Fatal("unnecessary reread")
				}
			}
			r := host.displayed[k]
			if r.version != next.DataVersion || r.data.Snapshot.Unified.TotalSeconds != int64(1-i) {
				t.Fatal("stale result", r)
			}
		}
		host.notify(next)
		host.notify(c)
		if host.reads != 4 || host.latest[keys[0]] != next.DataVersion {
			t.Fatal("regressed version")
		}
		host.closeWindow()
		if _, err = host.read(keys[0]); err != activity.ErrClosed || host.reads != 4 {
			t.Fatal("read after close")
		}
		// A new host connection has no version floor from its predecessor.
		fresh := newHost(s)
		if len(fresh.latest) != 0 {
			t.Fatal("stale connection state")
		}
		result := fresh.exit(session)
		if !result.released || result.code != 0 {
			t.Fatal(result)
		}
	}
}

func TestMockExitAndIndicators(t *testing.T) {
	now := time.Now()
	for _, v := range []string{"stalled", "retrying", "delayed"} {
		a := collector.WriteState{State: v, LastCommit: now}
		if banner(a, now.Add(29*time.Second)) || !banner(a, now.Add(30*time.Second)) {
			t.Fatal(v)
		}
	}
	if !banner(collector.WriteState{State: "verifying", Full: true, LostConfirmed: 1}, now) {
		t.Fatal("hidden loss")
	}
	if r := exitResult(nil, activity.ErrBusy, nil); r.released || r.code != -1 {
		t.Fatal(r)
	}
	if r := exitResult(collector.ErrWrite, nil, nil); !r.released || r.code != 10 {
		t.Fatal(r)
	}
	s := open(t, ":memory:", rules())
	session, err := collector.StartSource(t.Context(), s, source(func(context.Context, observe.Sink) error { return collector.ErrSource }), false)
	if err != nil || session.Wait() != collector.ErrSource {
		t.Fatal(err)
	}
	if r := newHost(s).exit(session); r.code != 11 || len(r.faults) != 1 || !r.released {
		t.Fatal(r)
	}
	session, err = collector.StartSource(t.Context(), s, source(func(_ context.Context, k observe.Sink) error {
		k.Submit(k.Gate(), sample(start, 0))
		k.Submit(k.Gate(), sample(start, 1))
		return collector.ErrSource
	}), false)
	if err != nil || session.Wait() != collector.ErrWrite {
		t.Fatal(err)
	}
	r := exitResult(session.Wait(), activity.ErrCloseFailed, session.Faults())
	if r.released || r.code != 12 || len(r.faults) != 4 || r.faults[0].Kind != "WriteLost" || r.faults[2].Kind != "Source" {
		t.Fatal(r)
	}
}

func TestHostMidnightFold(t *testing.T) {
	loc, err := time.LoadLocation("America/St_Johns")
	if err != nil {
		t.Fatal(err)
	}
	s := open(t, ":memory:", rules())
	host := newHost(s)
	defer host.closeWindow()
	key := reportKey{"2010-11-07", loc}
	old, err := host.read(key)
	if err != nil || len(old.data.Zone) != 2 || old.data.Zone[0].End >= old.data.Zone[1].Start {
		t.Fatal(err, old.data.Zone)
	}
	at := time.Date(2010, 11, 7, 2, 30, 20, 0, time.UTC)
	session, err := collector.StartSource(t.Context(), s, source(func(_ context.Context, k observe.Sink) error {
		for i := 0; i <= 15; i++ {
			p := sample(at, i)
			p.Video = true
			if !k.Submit(k.Gate(), p) {
				return collector.ErrSource
			}
		}
		return nil
	}), false)
	if err != nil || session.Wait() != nil {
		t.Fatal("replay failed", err)
	}
	change := <-session.Changes()
	for _, edge := range []time.Time{change.Start, change.End.Add(-time.Nanosecond)} {
		if edge.In(loc).Format(time.DateOnly) != "2010-11-06" {
			t.Fatal("expected both ends on the previous date", change)
		}
	}
	host.notify(change)
	if host.latest[key] != change.DataVersion || !host.deliver(old) {
		t.Fatal("accepted stale result", host.latest[key], change)
	}
	fresh, err := host.read(key)
	if err != nil || fresh.version != change.DataVersion || fresh.data.Snapshot.Unified.TotalSeconds != 15 || host.deliver(fresh) {
		t.Fatal("wrong refresh", err, fresh.version)
	}
}

func TestHostDayIntersections(t *testing.T) {
	loc, err := time.LoadLocation("America/St_Johns")
	if err != nil {
		t.Fatal(err)
	}
	host := newHost(open(t, ":memory:", rules()))
	defer host.closeWindow()
	key := reportKey{"2010-11-07", loc}
	if _, err := host.read(key); err != nil {
		t.Fatal(err)
	}
	first := time.Date(2010, 11, 7, 2, 30, 0, 0, time.UTC)
	gap := first.Add(time.Minute)
	second := first.Add(time.Hour)
	end := second.Add(24 * time.Hour)
	for i, tc := range []struct {
		from, to time.Time
		overlap  bool
	}{
		{first.Add(-time.Second), first, false},
		{first, first, false},
		{first, gap, true},
		{gap, second, false},
		{gap.Add(time.Minute), second.Add(-time.Minute), false},
		{gap.Add(-time.Nanosecond), gap.Add(time.Second), true},
		{second, end, true},
		{end, end.Add(time.Second), false},
	} {
		want := host.latest[key]
		version := uint64(i + 1)
		if tc.overlap {
			want = version
		}
		host.notify(collector.Change{Start: tc.from, End: tc.to, DataVersion: version})
		if got := host.latest[key]; got != want {
			t.Fatalf("[%v, %v) floor %d, want %d", tc.from, tc.to, got, want)
		}
	}
	// A first notification can race the initial read before Zone is known.
	pending := reportKey{"2010-11-06", loc}
	host.latest[pending] = 0
	host.notify(collector.Change{Start: gap, End: second, DataVersion: 9})
	if host.latest[pending] != 9 {
		t.Fatal("in-flight date missed notification")
	}
}
