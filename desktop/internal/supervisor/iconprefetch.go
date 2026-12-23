package supervisor

import (
	"bytes"
	"context"
	"sync"
	"time"

	"ohmytai/desktop/internal/appid"
)

const (
	defaultIconPrefetchDelay = 2500 * time.Millisecond
	prefetchStepGap          = 100 * time.Millisecond
	prefetchQueueLimit       = 16
	prefetchFreshLimit       = 512
	prefetchFailedLimit      = 128
	prefetchFailedTTL        = 10 * time.Minute
	prefetchTransientTTL     = 15 * time.Second
)

// iconPrefetcher quietly warms icons/<key>.png for already-confirmed, allowed
// apps while recording. All in-memory maps are strictly bounded, every enqueue
// is non-blocking, and every fetch double-checks authorization and revisions
// before and after invoking the helper subprocess.
type iconPrefetcher struct {
	sup     *Supervisor
	delay   time.Duration
	stepGap time.Duration
	now     func() time.Time

	mu          sync.Mutex
	stopped     bool
	started     bool
	done        chan struct{}
	pending     map[string]artSource
	order       []string
	knownFresh  map[string]time.Time
	failed      map[artSource]time.Time
	inFlightKey string
	inFlightSrc artSource
	resetSeq    uint64
	enqueueSeq  uint64

	signal chan struct{}
}

func newIconPrefetcher(s *Supervisor, delay time.Duration, now func() time.Time) *iconPrefetcher {
	if delay <= 0 {
		delay = defaultIconPrefetchDelay
	}
	if now == nil {
		now = time.Now
	}
	gap := min(prefetchStepGap, delay)
	if gap <= 0 {
		gap = time.Millisecond
	}
	return &iconPrefetcher{
		sup:        s,
		delay:      delay,
		stepGap:    gap,
		now:        now,
		pending:    make(map[string]artSource),
		knownFresh: make(map[string]time.Time),
		failed:     make(map[artSource]time.Time),
		signal:     make(chan struct{}, 1),
	}
}

func (p *iconPrefetcher) start(stop <-chan struct{}) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.started {
		p.mu.Unlock()
		return
	}
	p.started = true
	done := make(chan struct{})
	p.done = done
	p.mu.Unlock()
	go p.run(stop, done)
}

func (p *iconPrefetcher) wait() {
	if p == nil {
		return
	}
	p.mu.Lock()
	done := p.done
	p.mu.Unlock()
	if done != nil {
		<-done
	}
}

// enqueue schedules policyKey for debounced background prefetch. It never
// blocks and returns immediately with zero disk I/O if policyKey is already
// known fresh, in flight, cooling down, or if the bounded queue is full.
func (p *iconPrefetcher) enqueue(policyKey string, src artSource) {
	if p == nil || p.sup == nil || p.sup.icons == nil || !p.sup.icons.enabled {
		return
	}
	if !appid.ValidKey(policyKey) || !src.id.Valid() || src.loc.PID == 0 || src.loc.Born == 0 {
		return
	}
	now := p.now()
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	if mod, ok := p.knownFresh[policyKey]; ok {
		if !p.sup.icons.stale(mod) {
			p.mu.Unlock()
			return
		}
		delete(p.knownFresh, policyKey)
	}
	if p.inFlightKey == policyKey && p.inFlightSrc == src {
		p.mu.Unlock()
		return
	}
	if exp, ok := p.failed[src]; ok {
		if now.Before(exp) {
			p.mu.Unlock()
			return
		}
		delete(p.failed, src)
	}
	if _, exists := p.pending[policyKey]; exists {
		p.pending[policyKey] = src
		p.mu.Unlock()
		return
	}
	if len(p.pending) >= prefetchQueueLimit {
		p.mu.Unlock()
		return
	}
	p.pending[policyKey] = src
	p.order = append(p.order, policyKey)
	p.enqueueSeq++
	p.mu.Unlock()
	p.notify()
}

// reset cancels any pending debounce work and clears cached prefetch state.
func (p *iconPrefetcher) reset() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.resetSeq++
	clear(p.pending)
	p.order = p.order[:0]
	clear(p.knownFresh)
	clear(p.failed)
	p.mu.Unlock()
	p.notify()
}

func (p *iconPrefetcher) notify() {
	select {
	case p.signal <- struct{}{}:
	default:
	}
}

func (p *iconPrefetcher) markStopped() {
	p.mu.Lock()
	p.stopped = true
	p.resetSeq++
	clear(p.pending)
	p.order = p.order[:0]
	clear(p.knownFresh)
	clear(p.failed)
	p.mu.Unlock()
}

func (p *iconPrefetcher) hasPending() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.order) > 0
}

func (p *iconPrefetcher) currentResetSeq() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.resetSeq
}

func (p *iconPrefetcher) markFresh(resetSeq uint64, policyKey string, mod time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped || p.resetSeq != resetSeq {
		return
	}
	if _, exists := p.knownFresh[policyKey]; !exists && len(p.knownFresh) >= prefetchFreshLimit {
		var victim string
		var oldest time.Time
		for k, t := range p.knownFresh {
			if oldest.IsZero() || t.Before(oldest) {
				victim, oldest = k, t
			}
		}
		if victim != "" {
			delete(p.knownFresh, victim)
		}
	}
	p.knownFresh[policyKey] = mod
}

func (p *iconPrefetcher) markFailed(resetSeq uint64, src artSource, until time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped || p.resetSeq != resetSeq {
		return
	}
	if _, exists := p.failed[src]; !exists && len(p.failed) >= prefetchFailedLimit {
		now := p.now()
		var victim artSource
		var oldest time.Time
		for k, exp := range p.failed {
			if !now.Before(exp) {
				delete(p.failed, k)
				continue
			}
			if oldest.IsZero() || exp.Before(oldest) {
				victim, oldest = k, exp
			}
		}
		if len(p.failed) >= prefetchFailedLimit && victim != (artSource{}) {
			delete(p.failed, victim)
		}
	}
	p.failed[src] = until
}

func (p *iconPrefetcher) pop() (policyKey string, src artSource, resetSeq uint64, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped || len(p.order) == 0 {
		return "", artSource{}, p.resetSeq, false
	}
	policyKey = p.order[0]
	p.order[0] = ""
	p.order = p.order[1:]
	if len(p.order) == 0 {
		p.order = nil
	}
	src, ok = p.pending[policyKey]
	delete(p.pending, policyKey)
	if !ok {
		return "", artSource{}, p.resetSeq, false
	}
	p.inFlightKey = policyKey
	p.inFlightSrc = src
	return policyKey, src, p.resetSeq, true
}

func (p *iconPrefetcher) clearInFlight() {
	p.mu.Lock()
	p.inFlightKey = ""
	p.inFlightSrc = artSource{}
	p.mu.Unlock()
}

func (p *iconPrefetcher) run(stop <-chan struct{}, done chan struct{}) {
	defer close(done)
	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer == nil {
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timerC = nil
	}
	defer stopTimer()
	arm := func(d time.Duration) {
		stopTimer()
		if d <= 0 {
			d = time.Millisecond
		}
		if timer == nil {
			timer = time.NewTimer(d)
		} else {
			timer.Reset(d)
		}
		timerC = timer.C
	}

	var seenReset, seenEnqueue uint64
	for {
		select {
		case <-stop:
			p.markStopped()
			return
		case <-p.signal:
			p.mu.Lock()
			rSeq, eSeq, hasWork := p.resetSeq, p.enqueueSeq, len(p.order) > 0
			p.mu.Unlock()
			if rSeq != seenReset {
				seenReset = rSeq
				stopTimer()
			}
			if hasWork && (eSeq != seenEnqueue || timerC == nil) {
				seenEnqueue = eSeq
				arm(p.delay)
			} else if !hasWork {
				stopTimer()
			}
		case <-timerC:
			timerC = nil
			if !p.processOne(stop) {
				continue
			}
			select {
			case <-stop:
				p.markStopped()
				return
			default:
			}
			if p.hasPending() {
				arm(p.stepGap)
			}
		}
	}
}

func (p *iconPrefetcher) processOne(stop <-chan struct{}) bool {
	policyKey, src, startResetSeq, ok := p.pop()
	if !ok {
		return false
	}
	defer p.clearInFlight()

	select {
	case <-stop:
		return false
	default:
	}
	if !appid.Interactive() {
		return true
	}
	s := p.sup
	s.mu.Lock()
	allowed := s.settingsReady && !s.stopReq && s.set.Authorized() && !s.set.Paused &&
		s.st.Phase == Recording && s.sess != nil && !s.sess.Paused()
	if allowed {
		allowed = false
		for _, row := range s.set.Apps {
			if row.Key() == policyKey {
				allowed = iconAllowed(s.set, row)
				break
			}
		}
	}
	rev, capture := s.set.Rev, s.st.CaptureRev
	epoch := s.art.generation()
	iconRev := s.icons.revision()
	s.mu.Unlock()
	if !allowed {
		return true
	}

	// Skip spawning the helper if icons/<key>.png is already valid and fresh.
	var oldRaw []byte
	hadDisk := false
	if raw, mod, exists := s.icons.read(policyKey); exists {
		if !s.icons.stale(mod) {
			p.markFresh(startResetSeq, policyKey, mod)
			return true
		}
		oldRaw, hadDisk = raw, true
	}

	ctx, cancel := context.WithTimeout(s.life, appid.DefaultHelperTimeout)
	data, busy, transient := s.art.getWithStatus(ctx, src, epoch)
	timedOut := ctx.Err() != nil && s.life.Err() == nil
	cancel()
	if busy {
		return true
	}
	select {
	case <-stop:
		return false
	default:
	}
	newRaw, valid := appid.DecodeIconPNG(data.PNG)
	if !valid {
		if s.life.Err() == nil && p.currentResetSeq() == startResetSeq {
			ttl := prefetchFailedTTL
			if transient || timedOut {
				ttl = prefetchTransientTTL
			}
			p.markFailed(startResetSeq, src, p.now().Add(ttl))
		}
		return true
	}

	// Post-fetch gate: verify authorization, interactivity and revisions again.
	if !appid.Interactive() || !s.stillAllowedForIcon(rev, capture, epoch, policyKey) || p.currentResetSeq() != startResetSeq {
		return true
	}
	if hadDisk && bytes.Equal(newRaw, oldRaw) {
		if s.icons.touchIfRev(iconRev, policyKey) {
			p.markFresh(startResetSeq, policyKey, p.now())
		} else if s.life.Err() == nil && p.currentResetSeq() == startResetSeq && s.icons.revision() == iconRev {
			p.markFailed(startResetSeq, src, p.now().Add(prefetchFailedTTL))
		}
		return true
	}
	if s.icons.writeIfRev(iconRev, policyKey, newRaw) {
		p.markFresh(startResetSeq, policyKey, p.now())
		if s.d.OnIconPrefetch != nil {
			s.d.OnIconPrefetch()
		}
	} else if s.life.Err() == nil && p.currentResetSeq() == startResetSeq && s.icons.revision() == iconRev {
		p.markFailed(startResetSeq, src, p.now().Add(prefetchFailedTTL))
	}
	return true
}
