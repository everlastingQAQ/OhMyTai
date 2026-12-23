package supervisor

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/settings"
)

func TestIconCacheLRUAndTempCleanup(t *testing.T) {
	dir := t.TempDir()
	iconsDir := filepath.Join(dir, "icons")
	store := newIconStore(iconsDir, "", 3, 14*24*time.Hour, time.Now)

	// Plant a leftover temp file before writing.
	if err := os.MkdirAll(iconsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	staleTmp := filepath.Join(iconsDir, ".stale.png.tmp-99999")
	if err := os.WriteFile(staleTmp, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}

	var keys []string
	baseTime := time.Now().Add(-10 * time.Hour)
	for i := range 5 {
		id := appid.Classic(fmt.Sprintf("app%d.exe", i), "Co", fmt.Sprintf("App%d", i))
		keys = append(keys, id.ID)
		raw, _ := makeTestIconPNG(t, uint8(i*30), 80, 160)
		store.writeIfRev(0, id.ID, raw)
		// Stagger mtime deterministically so keys[0] is oldest, keys[4] is newest.
		mt := baseTime.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(filepath.Join(iconsDir, id.ID+".png"), mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	// Trigger one more write (of keys[4]) to enforce eviction with staggered mtimes.
	raw4, _ := makeTestIconPNG(t, 120, 80, 160)
	store.writeIfRev(0, keys[4], raw4)

	if _, err := os.Lstat(staleTmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale temp file was not cleaned up: %v", err)
	}
	for i, k := range keys {
		_, err := os.Lstat(filepath.Join(iconsDir, k+".png"))
		wantExist := i >= 2
		if wantExist && err != nil {
			t.Fatalf("expected newest key[%d] to stay: %v", i, err)
		}
		if !wantExist && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected oldest key[%d] evicted, err=%v", i, err)
		}
	}
}

func TestIconCacheLazyRefreshAndSilentDegradation(t *testing.T) {
	id := appid.Classic("refresh.exe", "Co", "Refresh")
	oldRaw, oldB64 := makeTestIconPNG(t, 10, 20, 30)
	newRaw, newB64 := makeTestIconPNG(t, 200, 150, 50)
	var currentPNG atomic.Value
	currentPNG.Store(oldB64)
	var calls atomic.Int32
	refreshed := make(chan struct{}, 4)

	l := newLab(t, "", func(d *Deps) {
		d.IconRefreshAge = 14 * 24 * time.Hour
		d.ReadArtwork = func(want appid.Identity, loc appid.Locator) appid.Artwork {
			calls.Add(1)
			select {
			case refreshed <- struct{}{}:
			default:
			}
			return appid.Artwork{Label: "Fresh", PNG: currentPNG.Load().(string)}
		}
	})
	l.grant()
	l.ids[1] = id
	l.runAt(0, repeat(1, 60))
	deadline := time.Now().Add(3 * time.Second)
	for l.sup.Status().Apps != 1 {
		if time.Now().After(deadline) {
			t.Fatal("app not published")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// 1. Initial miss -> calls helper and writes icons/<key>.png.
	got, e := l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, false)
	if e != nil || got[id.ID].PNG != oldB64 || calls.Load() != 1 {
		t.Fatalf("initial fetch: e=%v calls=%d got=%+v", e, calls.Load(), got)
	}
	<-refreshed

	// 2. Clear memory cache; fresh disk icon (<14d) returns immediately without calling helper!
	l.sup.art.clear()
	got, e = l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, true)
	if e != nil || got[id.ID].PNG != oldB64 || calls.Load() != 1 {
		t.Fatalf("fresh disk cacheOnly hit called helper: e=%v calls=%d", e, calls.Load())
	}
	got, e = l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, false)
	if e != nil || got[id.ID].PNG != oldB64 || calls.Load() != 1 {
		t.Fatalf("fresh disk hit called helper: e=%v calls=%d", e, calls.Load())
	}

	// 3. Age disk file > 14d; cacheOnly=true returns stale disk icon without invoking helper;
	// slow request runs helper lazily, updates mtime, and keeps bytes unchanged.
	iconPath := filepath.Join(l.dir, "icons", id.ID+".png")
	oldTime := time.Now().Add(-15 * 24 * time.Hour)
	if err := os.Chtimes(iconPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	got, e = l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, true)
	if e != nil || got[id.ID].PNG != oldB64 {
		t.Fatalf("stale disk cacheOnly hit should return immediately: e=%v got=%+v", e, got)
	}
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("stale disk cacheOnly hit invoked helper: calls=%d", calls.Load())
	}
	got, e = l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, false)
	if e != nil || got[id.ID].PNG != oldB64 {
		t.Fatalf("stale disk hit should return immediately: e=%v got=%+v", e, got)
	}
	select {
	case <-refreshed:
	case <-time.After(2 * time.Second):
		t.Fatal("lazy refresh did not trigger")
	}
	// Wait for touch to settle.
	for range 100 {
		fi, err := os.Stat(iconPath)
		if err == nil && time.Since(fi.ModTime()) < time.Hour {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	fi, err := os.Stat(iconPath)
	if err != nil || time.Since(fi.ModTime()) >= time.Hour {
		t.Fatalf("unchanged lazy refresh did not touch mtime: %v", err)
	}
	if b, _ := os.ReadFile(iconPath); !bytes.Equal(b, oldRaw) {
		t.Fatal("unchanged refresh altered bytes")
	}

	// 4. Age disk file > 14d again; bytes changed -> atomically replaced with newRaw.
	l.sup.art.clear()
	currentPNG.Store(newB64)
	if err := os.Chtimes(iconPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	got, e = l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, false)
	if e != nil || got[id.ID].PNG != oldB64 {
		t.Fatalf("stale hit before replace: e=%v got=%+v", e, got)
	}
	select {
	case <-refreshed:
	case <-time.After(2 * time.Second):
		t.Fatal("second lazy refresh did not trigger")
	}
	for range 100 {
		if b, err := os.ReadFile(iconPath); err == nil && bytes.Equal(b, newRaw) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if b, err := os.ReadFile(iconPath); err != nil || !bytes.Equal(b, newRaw) {
		t.Fatalf("changed lazy refresh did not replace file: err=%v", err)
	}

	// 5. Switching to Selected mode removes icon for auto-discovered (catalog) app.
	l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
	if _, err := os.Lstat(iconPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("icon remained after scope switch disallowed app: %v", err)
	}

	// 6. Broken/symlinked icons/ directory degrades silently without storage_error.
	if err := os.RemoveAll(filepath.Join(l.dir, "icons")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(l.dir, "icons")); err != nil {
		t.Fatal(err)
	}
	l.policy("select", id)
	l.pushFrame(70, 1, nil)
	l.pushFrame(71, 1, nil)
	got, e = l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, false)
	if e != nil || got[id.ID].PNG != newB64 {
		t.Fatalf("broken icons dir broke Artwork: e=%v got=%+v", e, got)
	}
	if ph := l.sup.Status().Phase; ph != Recording {
		t.Fatalf("broken icons dir triggered phase %s", ph)
	}
	l.close()
}

func TestIconCacheNeverPersistsEmptyOrOversizedResult(t *testing.T) {
	id := appid.Classic("empty.exe", "Co", "Empty")
	l := newLab(t, "", func(d *Deps) {
		d.ReadArtwork = func(appid.Identity, appid.Locator) appid.Artwork {
			return appid.Artwork{}
		}
	})
	l.grant()
	l.ids[1] = id
	l.runAt(0, repeat(1, 60))
	deadline := time.Now().Add(3 * time.Second)
	for l.sup.Status().Apps != 1 {
		if time.Now().After(deadline) {
			t.Fatal("app not published")
		}
		time.Sleep(5 * time.Millisecond)
	}
	got, e := l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, false)
	if e != nil || len(got) != 0 {
		t.Fatalf("empty artwork: e=%v got=%+v", e, got)
	}
	if _, err := os.Lstat(filepath.Join(l.dir, "icons")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty result created icons dir: %v", err)
	}
	l.close()
}

func waitFileBytes(t *testing.T, path string, want []byte, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if b, err := os.ReadFile(path); err == nil && bytes.Equal(b, want) {
			return
		}
		if time.Now().After(deadline) {
			b, err := os.ReadFile(path)
			t.Fatalf("timed out waiting for %s: err=%v len=%d", path, err, len(b))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestIconPrefetchExistingAndDiscoveredApps(t *testing.T) {
	existingID := appid.Classic("existing.exe", "Co", "Existing")
	discoveredID := appid.Classic("discovered.exe", "Co", "Discovered")
	existingRaw, existingB64 := makeTestIconPNG(t, 11, 22, 33)
	discoveredRaw, discoveredB64 := makeTestIconPNG(t, 44, 55, 66)

	var calls atomic.Int32
	var prefetchNotified atomic.Int32
	l := newLab(t, "", func(d *Deps) {
		d.IconPrefetchDelay = 25 * time.Millisecond
		d.OnIconPrefetch = func() { prefetchNotified.Add(1) }
		d.ReadArtwork = func(want appid.Identity, loc appid.Locator) appid.Artwork {
			calls.Add(1)
			switch want.ID {
			case existingID.ID:
				return appid.Artwork{Label: "ExistingApp", PNG: existingB64}
			case discoveredID.ID:
				return appid.Artwork{Label: "DiscoveredApp", PNG: discoveredB64}
			default:
				return appid.Artwork{}
			}
		}
	})
	l.waitPhase(ConsentNeeded)
	l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
	l.policy("select", existingID)
	l.change(Patch{Scope: &ScopePatch{Mode: settings.Automatic}})
	l.grant()
	l.ids[1] = existingID
	l.ids[2] = discoveredID

	waitNotified := func(want int32) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if prefetchNotified.Load() == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("prefetch notified = %d, want %d (calls=%d)", prefetchNotified.Load(), want, calls.Load())
	}

	// 1. Existing allowed app triggers debounced prefetch via onLocate.
	l.pushFrame(-1, 1, nil)
	l.pushFrame(0, 1, nil)
	existingPath := filepath.Join(l.dir, "icons", existingID.ID+".png")
	waitFileBytes(t, existingPath, existingRaw, 2*time.Second)
	waitNotified(1)
	if calls.Load() != 1 || prefetchNotified.Load() != 1 {
		t.Fatalf("existing prefetch: calls=%d notified=%d", calls.Load(), prefetchNotified.Load())
	}

	// Repeated foreground frames hit knownFresh with zero additional helper calls.
	for sec := 1; sec <= 5; sec++ {
		l.pushFrame(sec, 1, nil)
	}
	time.Sleep(60 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("knownFresh miss caused extra helper calls: %d", calls.Load())
	}

	// 2. Newly discovered app must NOT prefetch before commit/flushDiscoveries,
	// and MUST prefetch once committed and saved into settings.json.
	l.pushFrame(6, 2, nil)
	time.Sleep(60 * time.Millisecond)
	discoveredPath := filepath.Join(l.dir, "icons", discoveredID.ID+".png")
	if _, err := os.Lstat(discoveredPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unconfirmed discovery wrote icon early: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("unconfirmed discovery invoked helper: %d", calls.Load())
	}
	l.runAt(10, repeat(2, 60))
	waitFileBytes(t, discoveredPath, discoveredRaw, 2*time.Second)
	waitNotified(2)
	if calls.Load() != 2 || prefetchNotified.Load() != 2 {
		t.Fatalf("discovered prefetch: calls=%d notified=%d", calls.Load(), prefetchNotified.Load())
	}

	// 3. Fast cacheOnly Artwork immediately serves both prefetched icons with 0 new helper calls.
	got, e := l.sup.Artwork(t.Context(), l.view().Rev, []string{existingID.ID, discoveredID.ID}, true)
	if e != nil || got[existingID.ID].PNG != existingB64 || got[discoveredID.ID].PNG != discoveredB64 || calls.Load() != 2 {
		t.Fatalf("cacheOnly after prefetch: e=%v calls=%d got=%+v", e, calls.Load(), got)
	}
	l.close()
}

func TestIconPrefetchDebounce(t *testing.T) {
	id := appid.Classic("debounce.exe", "Co", "Debounce")
	raw, b64 := makeTestIconPNG(t, 77, 88, 99)
	var calls atomic.Int32
	l := newLab(t, "", func(d *Deps) {
		d.IconPrefetchDelay = 90 * time.Millisecond
		d.ReadArtwork = func(want appid.Identity, loc appid.Locator) appid.Artwork {
			calls.Add(1)
			return appid.Artwork{PNG: b64}
		}
	})
	l.waitPhase(ConsentNeeded)
	l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
	l.policy("select", id)
	l.grant()
	l.ids[1] = id
	l.pushFrame(-1, 1, nil)
	l.pushFrame(0, 1, nil)
	// Before debounce elapses, helper must not be called yet.
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatalf("prefetch fired before debounce elapsed: calls=%d", calls.Load())
	}
	waitFileBytes(t, filepath.Join(l.dir, "icons", id.ID+".png"), raw, 2*time.Second)
	if calls.Load() != 1 {
		t.Fatalf("expected 1 debounced call, got %d", calls.Load())
	}
	l.close()
}

func TestIconPrefetchInFlightRevocation(t *testing.T) {
	for _, action := range []string{"exclude", "pause", "scope", "stop"} {
		t.Run(action, func(t *testing.T) {
			id := appid.Classic("revoke.exe", "Co", "Revoke")
			_, b64 := makeTestIconPNG(t, 123, 45, 67)
			started := make(chan struct{})
			unblock := make(chan struct{})
			var startedOnce sync.Once
			release := sync.OnceFunc(func() { close(unblock) })
			defer release()

			l := newLab(t, "", func(d *Deps) {
				d.IconPrefetchDelay = 15 * time.Millisecond
				d.ReadArtwork = func(want appid.Identity, loc appid.Locator) appid.Artwork {
					startedOnce.Do(func() { close(started) })
					<-unblock
					return appid.Artwork{Label: "Late", PNG: b64}
				}
			})
			l.waitPhase(ConsentNeeded)
			if action != "scope" {
				l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
				l.policy("select", id)
			}
			l.grant()
			l.ids[1] = id
			if action == "scope" {
				// Auto-discovered catalog app becomes disallowed when switching to Selected.
				l.runAt(0, repeat(1, 60))
			} else {
				l.pushFrame(-1, 1, nil)
				l.pushFrame(0, 1, nil)
			}
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("prefetch did not start")
			}

			switch action {
			case "exclude":
				l.policy("exclude", id)
			case "pause":
				l.pause(true)
			case "scope":
				l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
			case "stop":
				l.sup.Stop()
				if res, ok := l.waitResult(2 * time.Second); !ok || res.Code != 0 {
					t.Fatalf("stop blocked on in-flight prefetch: ok=%v res=%+v", ok, res)
				}
			}

			release()
			time.Sleep(40 * time.Millisecond)

			iconPath := filepath.Join(l.dir, "icons", id.ID+".png")
			if _, err := os.Lstat(iconPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s: late prefetch wrote icon back to disk: %v", action, err)
			}
			if action != "stop" {
				l.close()
			}
		})
	}
}

func TestIconPrefetchBrokenDirDegradesSilentlyAndFailedCooldown(t *testing.T) {
	id := appid.Classic("broken.exe", "Co", "Broken")
	_, b64 := makeTestIconPNG(t, 15, 25, 35)
	called := make(chan struct{}, 4)
	var calls atomic.Int32

	l := newLab(t, "", func(d *Deps) {
		d.IconPrefetchDelay = 15 * time.Millisecond
		d.ReadArtwork = func(want appid.Identity, loc appid.Locator) appid.Artwork {
			calls.Add(1)
			select {
			case called <- struct{}{}:
			default:
			}
			if want.ID == id.ID {
				return appid.Artwork{PNG: b64}
			}
			return appid.Artwork{}
		}
	})
	l.waitPhase(ConsentNeeded)
	// Plant a symlink at icons/ before recording.
	if err := os.Symlink(t.TempDir(), filepath.Join(l.dir, "icons")); err != nil {
		t.Fatal(err)
	}
	failID := appid.Classic("noicon.exe", "Co", "NoIcon")
	l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
	l.policy("select", id)
	l.policy("select", failID)
	l.grant()
	l.ids[1] = id
	l.ids[2] = failID

	l.pushFrame(-1, 1, nil)
	l.pushFrame(0, 1, nil)
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("prefetch did not run")
	}
	time.Sleep(30 * time.Millisecond)
	if ph := l.sup.Status().Phase; ph != Recording {
		t.Fatalf("broken icons dir triggered phase %s", ph)
	}
	// Broken icons dir write failure must enter failed cooldown instead of spinning every debounce.
	afterBrokenWrite := calls.Load()
	for sec := 1; sec <= 4; sec++ {
		l.pushFrame(sec, 1, nil)
	}
	time.Sleep(60 * time.Millisecond)
	if calls.Load() != afterBrokenWrite {
		t.Fatalf("broken icons dir spun prefetch repeatedly: %d -> %d", afterBrokenWrite, calls.Load())
	}

	// Failed extraction enters 10m cooldown for same {id, PID, Born}.
	l.pushFrame(5, 2, nil)
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("second prefetch did not run")
	}
	before := calls.Load()
	for sec := 6; sec <= 9; sec++ {
		l.pushFrame(sec, 2, nil)
	}
	time.Sleep(50 * time.Millisecond)
	if calls.Load() != before {
		t.Fatalf("failed extraction was not cooled down: %d -> %d", before, calls.Load())
	}

	// Queue bound (16) never blocks even under burst enqueue.
	for i := range 32 {
		extra := appid.Classic(fmt.Sprintf("burst%d.exe", i), "Co", fmt.Sprintf("Burst%d", i))
		l.sup.prefetch.enqueue(extra.ID, artSource{id: extra, loc: appid.Locator{PID: uint32(100 + i), Born: uint64(100 + i)}})
	}
	l.sup.prefetch.mu.Lock()
	qLen := len(l.sup.prefetch.pending)
	l.sup.prefetch.mu.Unlock()
	if qLen > prefetchQueueLimit {
		t.Fatalf("prefetch queue exceeded bound %d: %d", prefetchQueueLimit, qLen)
	}
	l.close()
}

func TestIconPrefetchTransientShortCooldown(t *testing.T) {
	transID := appid.Classic("transient.exe", "Co", "Transient")
	permID := appid.Classic("perm.exe", "Co", "Perm")
	raw, b64 := makeTestIconPNG(t, 60, 120, 180)

	var clockMu sync.Mutex
	curTime := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curTime
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		curTime = curTime.Add(d)
		clockMu.Unlock()
	}

	var transCalls, permCalls atomic.Int32
	transDone := make(chan struct{}, 4)
	permDone := make(chan struct{}, 4)

	l := newLab(t, "", func(d *Deps) {
		d.IconPrefetchDelay = 15 * time.Millisecond
		d.ReadArtworkStatus = func(want appid.Identity, loc appid.Locator) (appid.Artwork, bool) {
			switch want.ID {
			case transID.ID:
				n := transCalls.Add(1)
				select {
				case transDone <- struct{}{}:
				default:
				}
				if n == 1 {
					return appid.Artwork{}, true // transient failure -> 15s cooldown
				}
				return appid.Artwork{PNG: b64}, false
			case permID.ID:
				permCalls.Add(1)
				select {
				case permDone <- struct{}{}:
				default:
				}
				return appid.Artwork{}, false // confirmed empty -> 10m cooldown
			default:
				return appid.Artwork{}, false
			}
		}
	})
	l.sup.prefetch.mu.Lock()
	l.sup.prefetch.now = nowFn
	l.sup.prefetch.mu.Unlock()

	l.waitPhase(ConsentNeeded)
	l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
	l.policy("select", transID)
	l.policy("select", permID)
	l.grant()
	l.ids[1] = transID
	l.ids[2] = permID

	// Trigger initial prefetch for both apps.
	l.pushFrame(-1, 1, nil)
	l.pushFrame(0, 1, nil)
	select {
	case <-transDone:
	case <-time.After(2 * time.Second):
		t.Fatal("transient prefetch did not run")
	}
	l.pushFrame(1, 2, nil)
	select {
	case <-permDone:
	case <-time.After(2 * time.Second):
		t.Fatal("permanent prefetch did not run")
	}
	// Wait briefly for markFailed to record.
	time.Sleep(30 * time.Millisecond)

	// At +10s: neither should retry yet.
	advance(10 * time.Second)
	l.pushFrame(2, 1, nil)
	l.pushFrame(3, 2, nil)
	time.Sleep(45 * time.Millisecond)
	if transCalls.Load() != 1 || permCalls.Load() != 1 {
		t.Fatalf("retried too early at +10s: trans=%d perm=%d", transCalls.Load(), permCalls.Load())
	}

	// At +16s (past 15s transient cooldown, well before 10m permanent cooldown):
	// expire artCache entry so helper is actually invoked on retry.
	advance(6 * time.Second)
	l.sup.art.clear()
	l.pushFrame(4, 1, nil)
	l.pushFrame(5, 2, nil)
	waitFileBytes(t, filepath.Join(l.dir, "icons", transID.ID+".png"), raw, 2*time.Second)
	time.Sleep(45 * time.Millisecond)
	if transCalls.Load() != 2 {
		t.Fatalf("transient failure did not retry after 15s: calls=%d", transCalls.Load())
	}
	if permCalls.Load() != 1 {
		t.Fatalf("permanent failure retried during 10m cooldown: calls=%d", permCalls.Load())
	}
	l.close()
}
