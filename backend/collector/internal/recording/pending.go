package recording

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/timeline"
)

const (
	MaxSeconds = 3600
	MaxBytes   = 4 << 20
)

// WriteState is an anonymous snapshot. Unconfirmed includes both the batch
// being verified and any outcome left unknown at the end of the session.
type WriteState struct {
	State, Class                     string
	PendingSeconds, PendingBytes     int
	CommittedSeconds, SkippedSeconds int
	Unconfirmed, LostConfirmed       int
	NearCapacity, Full               bool
	LastCommit, Since                time.Time
}

// Loss is a half-open UTC interval. If Mixed is set it is a bounding
// interval only. Seconds always counts exactly the discarded observations.
type Loss struct {
	Start, End time.Time
	Seconds    int
	Mixed      bool
}

type charge struct {
	start int64
	size  int
}
type node struct {
	group timeline.Span
	cost  charge
	next  *node
}

// Pending has one producer and one consumer. The consumer retains each
// charge through admission, the entire attempt, retry and verification.
// Its mutex guards ownership transitions only. No I/O under this mutex.
type Pending struct {
	mu                         sync.Mutex
	head, tail                 *node
	batch                      []charge
	inFlight, unknown          bool
	ended, abandoned, finished bool
	seconds, bytes             int
	state                      WriteState
	phase, lastClass           string
	losses                     []Loss
	wake, retry, changes       chan struct{}
	ctx                        context.Context
	cancel                     context.CancelFunc
}

func NewPending(seconds, bytes int) *Pending {
	now := time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	return &Pending{ctx: ctx, cancel: cancel, seconds: seconds, bytes: bytes,
		wake: make(chan struct{}, 1), retry: make(chan struct{}, 1), changes: make(chan struct{}, 1),
		state: WriteState{State: "ok", LastCommit: now, Since: now}}
}
func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}
func (p *Pending) Changes() <-chan struct{} { return p.changes }
func (p *Pending) RetryNow()                { signal(p.retry) }

// Conservative accounting on amd64: queue node and batch metadata, space
// for each vote even when expanded into an Event, and owned string bytes.
// The 32-group ingress and temporary allocations made by SQLite are separate.
func cost(g timeline.Span) int {
	n := 128
	vote := func(v timeline.Candidate) { n += 96 + len(v.App) + len(v.Domain) }
	for _, v := range g.Candidates {
		vote(v)
	}
	if g.Exclusion.App != "" {
		vote(g.Exclusion)
	}
	for _, stop := range []bool{g.Unknown, g.Paused, g.Locked, g.Sleeping} {
		if stop {
			n += 96
		}
	}
	if n == 128 {
		n += 96
	}
	return n
}

func own(g timeline.Span) timeline.Span {
	clone := func(v timeline.Candidate) timeline.Candidate {
		v.App = strings.Clone(v.App)
		v.Domain = strings.Clone(v.Domain)
		return v
	}
	g.Exclusion = clone(g.Exclusion)
	g.Candidates = slices.Clone(g.Candidates)
	for i, v := range g.Candidates {
		g.Candidates[i] = clone(v)
	}
	return g
}

func (p *Pending) Push(g timeline.Span) {
	size := cost(g)
	p.mu.Lock()
	defer p.mu.Unlock()
	s := &p.state
	if p.abandoned || p.phase == "failed" || s.PendingSeconds >= p.seconds || size > p.bytes-s.PendingBytes {
		if !p.abandoned && p.phase != "failed" {
			s.Full = true
		}
		p.lose(g.Start)
		p.update()
		return
	}
	item := &node{group: own(g), cost: charge{g.Start, size}}
	if p.tail == nil {
		p.head = item
	} else {
		p.tail.next = item
	}
	p.tail = item
	s.PendingSeconds++
	s.PendingBytes += size
	s.Full = s.Full || s.PendingSeconds == p.seconds || s.PendingBytes == p.bytes
	p.update()
	signal(p.wake)
}

func (p *Pending) End() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ended = true
	signal(p.wake)
}

func (p *Pending) next() (timeline.Span, bool) {
	for {
		p.mu.Lock()
		if p.abandoned {
			p.mu.Unlock()
			return timeline.Span{}, false
		}
		if p.head != nil {
			g := p.head.group
			p.mu.Unlock()
			return g, true
		}
		ended := p.ended
		p.mu.Unlock()
		if ended {
			return timeline.Span{}, false
		}
		<-p.wake
	}
}

func (p *Pending) pop() charge {
	item := p.head
	p.head = item.next
	if p.head == nil {
		p.tail = nil
	}
	return item.cost
}
func (p *Pending) free(c charge) {
	p.state.PendingSeconds--
	p.state.PendingBytes -= c.size
	p.state.Full = false
}
func (p *Pending) admit(skip bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.abandoned {
		return
	}
	c := p.pop()
	if skip {
		p.free(c)
		p.state.SkippedSeconds++
		p.update()
	} else {
		p.batch = append(p.batch, c)
	}
}

func (p *Pending) Begin() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.abandoned {
		return false
	}
	p.inFlight = true
	return true
}

// Begin brackets each write attempt and each verification. Abandon keeps
// the batch of a call already begun, and that call reports its actual final
// outcome: Committed saves it, NotStarted after a verification proves it lost,
// and CommitUnknown leaves it unconfirmed. Abandon between calls releases an
// unknown batch as unconfirmed, and later results are refused.
func (p *Pending) Resolve(result activity.Outcome, class string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.abandoned && !p.inFlight {
		return false
	}
	p.inFlight = false
	if class != "" {
		p.lastClass, p.state.Class = class, class
	}
	p.unknown = result == activity.CommitUnknown
	p.state.Unconfirmed = 0
	if p.unknown {
		p.state.Unconfirmed = len(p.batch)
	}
	if result == activity.Committed {
		p.state.CommittedSeconds += len(p.batch)
		p.state.LastCommit = time.Now()
		p.phase, p.state.Class = "", ""
		p.releaseBatch(true)
	} else if p.abandoned {
		p.releaseBatch(false)
	}
	p.update()
	return !p.abandoned || result == activity.Committed
}

func (p *Pending) releaseBatch(saved bool) {
	for _, c := range p.batch {
		if !saved && !p.unknown {
			p.lose(c.start)
		}
		p.free(c)
	}
	p.batch = p.batch[:0]
	p.unknown = false
}
func (p *Pending) discard() {
	if !p.inFlight {
		p.releaseBatch(false)
	}
	for p.head != nil {
		c := p.pop()
		p.lose(c.start)
		p.free(c)
	}
	p.state.Full = false
}

func (p *Pending) Abandon() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.abandoned || p.finished {
		return
	}
	p.abandoned = true
	p.cancel()
	p.discard()
	if p.phase != "failed" {
		p.phase = ""
	}
	p.update()
	signal(p.wake)
}

func (p *Pending) Status(state, class string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.abandoned {
		return
	}
	p.phase, p.state.Class = state, class
	if class != "" {
		p.lastClass = class
	}
	if state == "failed" {
		p.discard()
	}
	p.update()
}

// Run is the sole consumer. A day boundary flushes the old batch before
// the new head is examined. A failing read never advances that head.
func (p *Pending) Run(handle Handle, notify func(Batch)) {
	saver := Saver{Handle: handle, Owner: p, Retry: p.retry}
	var w Batcher
	flush := func() bool {
		batch := w.Freeze()
		if len(batch) == 0 {
			return true
		}
		if err := saver.Save(p.ctx, batch); err != nil {
			return false
		}
		notify(batch)
		return true
	}
	for {
		g, ok := p.next()
		if !ok {
			flush()
			return
		}
		if handle == nil {
			p.Status("failed", "permanent")
			return
		}
		if w.Before(g) && !flush() {
			return
		}
		skip, err := w.Admit(p.ctx, &saver, g)
		if err != nil {
			if err != ErrWrite && p.ctx.Err() == nil {
				p.Status("failed", "permanent")
			}
			return
		}
		p.admit(skip)
		if w.Due() && !flush() {
			return
		}
	}
}

func (p *Pending) Finish() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cancel()
	p.finished = true
	close(p.changes)
	if p.state.Unconfirmed != 0 || p.state.LostConfirmed != 0 || p.phase == "failed" {
		return ErrWrite
	}
	return nil
}
