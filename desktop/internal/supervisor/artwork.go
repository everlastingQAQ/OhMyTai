package supervisor

import (
	"bytes"
	"context"
	"encoding/base64"
	"sync"
	"time"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/ipc"
)

type artSource struct {
	id  appid.Identity
	loc appid.Locator
}
type artEntry struct {
	ready     chan struct{}
	value     appid.Artwork
	transient bool
	last      time.Time
	expires   time.Time
}

type artStatusReader func(appid.Identity, appid.Locator) (appid.Artwork, bool)

// Shell providers can stall. The cache, outstanding native calls, and
// lifetime of successful and failed lookups are all bounded. The recorder
// never waits for this code. The only caller is the settings/apps page.
type artCache struct {
	mu      sync.Mutex
	items   map[artSource]*artEntry
	read    artStatusReader
	workers chan struct{}
	epoch   uint64
}

const (
	artLimit        = 128
	artPositiveTTL  = 10 * time.Minute
	artNegativeTTL  = time.Minute
	artTransientTTL = 10 * time.Second
)

func artTTL(value appid.Artwork, transient bool) time.Duration {
	if value != (appid.Artwork{}) {
		return artPositiveTTL
	}
	if transient {
		return artTransientTTL
	}
	return artNegativeTTL
}

func newArtCache(read appid.Reader) *artCache {
	if read == nil {
		// Never fall back to in-process COM Shell extraction in the background.
		return newArtCacheWithStatus(nil)
	}
	return newArtCacheWithStatus(func(id appid.Identity, loc appid.Locator) (appid.Artwork, bool) {
		return read(id, loc), false
	})
}

func newArtCacheWithStatus(read artStatusReader) *artCache {
	if read == nil {
		read = func(appid.Identity, appid.Locator) (appid.Artwork, bool) { return appid.Artwork{}, false }
	}
	return &artCache{read: read, items: make(map[artSource]*artEntry), workers: make(chan struct{}, 2)}
}
func (a *artCache) clear() {
	a.mu.Lock()
	a.epoch++
	clear(a.items)
	a.mu.Unlock()
}
func (a *artCache) generation() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.epoch
}

// peek returns an already-completed, unexpired in-memory entry without
// spawning any helper work.
func (a *artCache) peek(src artSource, epoch uint64) (appid.Artwork, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.epoch != epoch {
		return appid.Artwork{}, false
	}
	e := a.items[src]
	if e == nil || e.expires.IsZero() || !time.Now().Before(e.expires) {
		return appid.Artwork{}, false
	}
	e.last = time.Now()
	return e.value, true
}

func (a *artCache) evictLocked() {
	if len(a.items) < artLimit {
		return
	}
	var victim artSource
	var oldest time.Time
	for k, v := range a.items {
		if !v.expires.IsZero() && (oldest.IsZero() || v.last.Before(oldest)) {
			victim, oldest = k, v.last
		}
	}
	delete(a.items, victim)
}

func (a *artCache) get(ctx context.Context, src artSource, epoch uint64) appid.Artwork {
	art, _, _ := a.getWithStatus(ctx, src, epoch)
	return art
}

func (a *artCache) getWithStatus(ctx context.Context, src artSource, epoch uint64) (appid.Artwork, bool, bool) {
	a.mu.Lock()
	if a.epoch != epoch || ctx.Err() != nil {
		a.mu.Unlock()
		return appid.Artwork{}, false, false
	}
	now := time.Now()
	e := a.items[src]
	if e == nil || !e.expires.IsZero() && !now.Before(e.expires) {
		select {
		case a.workers <- struct{}{}:
		default:
			a.mu.Unlock()
			return appid.Artwork{}, true, false
		}
		if e == nil {
			a.evictLocked()
		}
		e = &artEntry{ready: make(chan struct{})}
		a.items[src] = e
		go func() {
			value, transient := a.read(src.id, src.loc)
			ttl := artTTL(value, transient)
			a.mu.Lock()
			// An edit/pause can revoke the entry while the helper is busy.
			if a.items[src] == e && a.epoch == epoch {
				e.value = value
				e.transient = value == (appid.Artwork{}) && transient
				e.expires = time.Now().Add(ttl)
			}
			<-a.workers
			close(e.ready)
			a.mu.Unlock()
		}()
	}
	e.last = now
	a.mu.Unlock()
	select {
	case <-ctx.Done():
		return appid.Artwork{}, false, false
	case <-e.ready:
		return e.value, false, e.transient
	}
}

// refreshAsync triggers one bounded background lookup for an expired disk icon
// without blocking the caller. It skips silently if an entry is already fresh
// or in flight, or if all workers are busy.
func (a *artCache) refreshAsync(src artSource, epoch uint64, onDone func(appid.Artwork)) {
	a.mu.Lock()
	if a.epoch != epoch {
		a.mu.Unlock()
		return
	}
	now := time.Now()
	e := a.items[src]
	if e != nil && (e.expires.IsZero() || now.Before(e.expires)) {
		a.mu.Unlock()
		return
	}
	select {
	case a.workers <- struct{}{}:
	default:
		a.mu.Unlock()
		return
	}
	if e == nil {
		a.evictLocked()
	}
	e = &artEntry{ready: make(chan struct{}), last: now}
	a.items[src] = e
	a.mu.Unlock()
	go func() {
		value, transient := a.read(src.id, src.loc)
		ttl := artTTL(value, transient)
		a.mu.Lock()
		stillValid := a.items[src] == e && a.epoch == epoch
		if stillValid {
			e.value = value
			e.transient = value == (appid.Artwork{}) && transient
			e.expires = time.Now().Add(ttl)
		}
		<-a.workers
		close(e.ready)
		a.mu.Unlock()
		if stillValid && onDone != nil {
			onDone(value)
		}
	}()
}

// Artwork returns only requested, authorized rows. While paused or when
// cacheOnly is true, it reads only already-cached entries (memory/disk) and
// never spawns or waits on the helper subprocess. While recording with
// cacheOnly=false, fresh disk hits return immediately; expired disk hits for
// running apps refresh lazily; misses query the helper on demand. If a later
// item in a slow batch times out after earlier items succeeded, the partial
// results are still verified, persisted and returned. Label and Hint remain
// memory-only and are never persisted.
func (s *Supervisor) Artwork(ctx context.Context, rev uint64, keys []string, cacheOnly bool) (map[string]appid.Artwork, *ipc.Error) {
	if len(keys) == 0 || len(keys) > 16 {
		return nil, ipc.E(ipc.CodeBadRequest, false)
	}
	if !appid.Interactive() {
		return nil, ipc.E(ipc.CodeUnavailable, false)
	}
	s.mu.Lock()
	r, ph, capture := s.catalog, s.st.Phase, s.st.CaptureRev
	if !s.settingsReady || s.stopReq || !s.set.Authorized() {
		s.mu.Unlock()
		return nil, ipc.Unavailable(ph)
	}
	switch ph {
	case Recording:
		if r == nil || s.sess == nil || s.sess.Paused() || s.set.Paused {
			s.mu.Unlock()
			return nil, ipc.Unavailable(ph)
		}
	case Paused:
	default:
		s.mu.Unlock()
		return nil, ipc.Unavailable(ph)
	}
	if rev != s.set.Rev {
		s.mu.Unlock()
		return nil, ipc.E(ipc.CodeConflict, false)
	}
	requested := map[string]bool{}
	for _, key := range keys {
		if key != "" && len(key) <= 255 {
			requested[key] = true
		}
	}
	type artTarget struct {
		reqKey      string
		policyKey   string
		src         artSource
		hasLoc      bool
		canFallback bool
	}
	var targets []artTarget
	if ph == Recording && r != nil {
		r.mu.Lock()
	}
	for _, row := range s.set.Apps {
		k := row.ID
		if k == "" {
			k = row.Exe
		}
		if !requested[k] || !iconAllowed(s.set, row) {
			continue
		}
		t := artTarget{reqKey: k, policyKey: row.Key()}
		if ph == Recording && r != nil {
			if info, ok := r.locators[t.policyKey]; ok {
				t.src, t.hasLoc = info, true
			} else {
				id := appid.Identity{ID: t.policyKey, Exe: row.Exe}
				if id.Valid() && !(id.ID[0] != 'p' && appid.SharedHost(id.Exe)) {
					t.src, t.canFallback = artSource{id: id}, true
				}
			}
		}
		targets = append(targets, t)
	}
	if ph == Recording && r != nil {
		r.mu.Unlock()
	}
	epoch := s.art.generation()
	iconRev := s.icons.revision()
	s.mu.Unlock()

	type pendingIcon struct {
		policyKey string
		raw       []byte
	}
	var toPersist []pendingIcon
	out := map[string]appid.Artwork{}
	sawTimeout := false
	sawBusy := false
	sawTransient := false

	for _, t := range targets {
		if ctx.Err() != nil {
			sawTimeout = true
			break
		}
		if ph == Paused {
			if raw, _, ok := s.icons.read(t.policyKey); ok {
				out[t.reqKey] = appid.Artwork{PNG: base64.StdEncoding.EncodeToString(raw)}
			}
			continue
		}
		// Recording phase: prefer unexpired in-memory result (which carries Label/Hint too).
		if t.hasLoc || t.canFallback {
			if mem, ok := s.art.peek(t.src, epoch); ok && mem != (appid.Artwork{}) {
				out[t.reqKey] = mem
				continue
			}
		}
		// Disk hit returns immediately; stale hits for running apps refresh lazily on slow requests only.
		if raw, mod, ok := s.icons.read(t.policyKey); ok {
			out[t.reqKey] = appid.Artwork{PNG: base64.StdEncoding.EncodeToString(raw)}
			if !cacheOnly && t.hasLoc && s.icons.stale(mod) {
				oldRaw := raw
				policyKey := t.policyKey
				s.art.refreshAsync(t.src, epoch, func(fresh appid.Artwork) {
					if !appid.Interactive() {
						return
					}
					newRaw, valid := appid.DecodeIconPNG(fresh.PNG)
					if !valid {
						return
					}
					if !s.stillAllowedForIcon(rev, capture, epoch, policyKey) {
						return
					}
					if !bytes.Equal(newRaw, oldRaw) {
						s.icons.writeIfRev(iconRev, policyKey, newRaw)
					} else {
						s.icons.touchIfRev(iconRev, policyKey)
					}
				})
			}
			continue
		}
		// Fast path never blocks on or spawns the helper subprocess.
		if cacheOnly {
			continue
		}
		// Disk miss: fetch on demand via live locator or helper-side fallback lookup.
		if !t.hasLoc && !t.canFallback {
			continue
		}
		callCtx := ctx
		var callCancel context.CancelFunc
		if len(out) > 0 {
			if dl, ok := ctx.Deadline(); ok {
				rem := time.Until(dl)
				if rem <= 50*time.Millisecond {
					sawTimeout = true
					break
				}
				reserve := min(max(rem/10, 50*time.Millisecond), 150*time.Millisecond)
				callCtx, callCancel = context.WithDeadline(ctx, dl.Add(-reserve))
			}
		}
		data, busy, transient := s.art.getWithStatus(callCtx, t.src, epoch)
		timedOut := callCtx.Err() != nil
		if callCancel != nil {
			callCancel()
		}
		if data != (appid.Artwork{}) {
			out[t.reqKey] = data
			if raw, ok := appid.DecodeIconPNG(data.PNG); ok {
				toPersist = append(toPersist, pendingIcon{policyKey: t.policyKey, raw: raw})
			}
		} else if busy {
			sawBusy = true
		} else if transient {
			sawTransient = true
		}
		if timedOut {
			sawTimeout = true
			break
		}
	}
	if len(out) == 0 {
		if ctx.Err() != nil || sawTimeout || sawTransient {
			return nil, ipc.E(ipc.CodeTimeout, true)
		}
		if sawBusy {
			return nil, ipc.E(ipc.CodeBusy, true)
		}
	}
	if !appid.Interactive() {
		return nil, ipc.E(ipc.CodeUnavailable, false)
	}
	s.mu.Lock()
	ok := s.settingsReady && !s.stopReq && s.set.Authorized() && s.st.Phase == ph &&
		s.st.CaptureRev == capture && s.set.Rev == rev && s.art.generation() == epoch
	if ok && ph == Recording {
		ok = s.sess != nil && !s.sess.Paused() && s.catalog == r
	}
	curPhase := s.st.Phase
	s.mu.Unlock()
	if !ok {
		return nil, ipc.Unavailable(curPhase)
	}
	for _, item := range toPersist {
		s.icons.writeIfRev(iconRev, item.policyKey, item.raw)
	}
	return out, nil
}

func (s *Supervisor) stillAllowedForIcon(rev, capture, epoch uint64, policyKey string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settingsReady || s.stopReq || !s.set.Authorized() || s.set.Paused || s.st.Phase != Recording ||
		s.sess == nil || s.sess.Paused() || s.st.CaptureRev != capture || s.set.Rev != rev || s.art.generation() != epoch {
		return false
	}
	for _, row := range s.set.Apps {
		if row.Key() == policyKey {
			return iconAllowed(s.set, row)
		}
	}
	return false
}
