package supervisor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/settings"
)

func TestArtworkBoundsAndNegativeCache(t *testing.T) {
	var calls atomic.Int32
	a := newArtCache(func(id appid.Identity, l appid.Locator) appid.Artwork {
		calls.Add(1)
		if l.Born == 1 {
			return appid.Artwork{}
		}
		return appid.Artwork{Label: id.Exe}
	})
	key := func(i int) artSource {
		return artSource{appid.Classic(fmt.Sprintf("tool%d.exe", i), "", ""), appid.Locator{PID: uint32(i), Born: uint64(i)}}
	}
	fetch := func(i int) appid.Artwork { return a.get(t.Context(), key(i), 0) }
	for i := 1; i <= artLimit; i++ {
		first := fetch(i)
		if first != fetch(i) || (first.Label == "") != (i == 1) {
			t.Fatal("inconsistent result", i)
		}
	}
	if calls.Load() != artLimit || len(a.items) != artLimit {
		t.Fatal("duplicate lookup")
	}
	a.items[key(1)].expires = time.Now().Add(-time.Second)
	fetch(1)
	if calls.Load() != artLimit+1 {
		t.Fatal("failure cached forever")
	}
	fetch(artLimit + 1)
	if len(a.items) != artLimit || a.items[key(1)] == nil {
		t.Fatal("unbounded cache or wrong victim")
	}
	a.clear()
	if len(a.items) != 0 || fetch(2).Label != "" || calls.Load() != artLimit+2 {
		t.Fatal("expired epoch")
	}
	t.Logf("T16 positive/negative cache hits=%d native_calls=%d max_entries=%d cleared=%d", artLimit, calls.Load(), artLimit, len(a.items))
}

func TestArtworkConcurrencyAndCancellation(t *testing.T) {
	ready := make(chan struct{}, 4)
	unblock := make(chan struct{})
	release := sync.OnceFunc(func() { close(unblock) })
	defer release()
	var calls atomic.Int32
	a := newArtCache(func(id appid.Identity, l appid.Locator) appid.Artwork {
		calls.Add(1)
		ready <- struct{}{}
		<-unblock
		return appid.Artwork{Label: "late"}
	})
	source := func(pid uint32) artSource {
		return artSource{appid.Classic("sample.exe", "", ""), appid.Locator{PID: pid, Born: 1}}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out := make(chan appid.Artwork, 3)
	for i := uint32(1); i <= 2; i++ {
		go func() { out <- a.get(t.Context(), source(i), 0) }()
		select {
		case <-ready:
		case <-time.After(time.Second):
			t.Fatal("worker missing")
		}
	}
	if a.get(t.Context(), source(3), 0).Label != "" {
		t.Fatal("overflow")
	}
	go func() { out <- a.get(ctx, source(1), 0) }()
	cancel()
	select {
	case r := <-out:
		if r.Label != "" {
			t.Fatal("canceled result")
		}
	case <-time.After(time.Second):
		t.Fatal("canceled wait")
	}
	a.clear()
	release()
	for range 2 {
		if (<-out).Label != "" {
			t.Fatal("published after revocation")
		}
	}
	if calls.Load() != 2 || len(a.items) != 0 || len(a.workers) != 0 {
		t.Fatal("worker limit or cache")
	}
}

func TestSlowArtworkCannotBlockOrOutliveScope(t *testing.T) {
	for _, action := range []string{"pause", "exclude", "quit"} {
		t.Run(action, func(t *testing.T) {
			id := appid.Classic("sample.exe", "Example", "Sample")
			started := make(chan struct{})
			unblock := make(chan struct{})
			release := sync.OnceFunc(func() { close(unblock) })
			defer release()
			l := newLab(t, "", func(d *Deps) {
				d.ReadArtwork = func(want appid.Identity, loc appid.Locator) appid.Artwork {
					if want != id {
						t.Error("wrong owner")
					}
					if loc == (appid.Locator{}) {
						return appid.Artwork{}
					}
					if loc.PID != 1 || loc.Born != 10 {
						t.Error("wrong locator")
					}
					close(started)
					<-unblock
					return appid.Artwork{Label: "delayed", PNG: "unused"}
				}
			})
			l.waitPhase(ConsentNeeded)
			l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
			l.policy("select", id)
			keys := []string{id.ID}
			if _, e := l.sup.Artwork(t.Context(), l.view().Rev, keys, false); e == nil {
				t.Fatal("before grant")
			}
			l.grant()
			l.ids[1] = id
			rev := l.view().Rev
			if _, e := l.sup.Artwork(t.Context(), rev-1, keys, false); e == nil || e.Code != ipc.CodeConflict {
				t.Fatal("stale revision")
			}
			if _, e := l.sup.Artwork(t.Context(), rev, make([]string, 17), false); e == nil || e.Code != ipc.CodeBadRequest {
				t.Fatal("batch bound")
			}
			if data, e := l.sup.Artwork(t.Context(), rev, keys, false); e != nil || len(data) != 0 {
				t.Fatal("unused app")
			}
			l.pushFrame(-1, 1, nil)
			l.pushFrame(0, 1, nil)
			done := make(chan bool, 1)
			go func() {
				v, e := l.sup.Artwork(t.Context(), rev, keys, false)
				done <- e != nil && len(v) == 0
			}()
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("artwork missing")
			}
			for i := 1; i <= 60; i++ {
				l.pushFrame(i, 1, nil)
			}
			switch action {
			case "pause":
				l.pause(true)
			case "exclude":
				l.policy("exclude", id)
			}
			l.close()
			release()
			if !<-done {
				t.Fatal("stale response")
			}
			reopened := newLab(t, l.dir)
			reopened.waitPhase(Recording, Paused)
			d := reopened.read("2026-12-01")
			// Pause can discard the final observation if still in flight.
			if got := sum(d, "sample"); got < 59 || got > 60 || action == "quit" && got != 60 {
				t.Fatal("slow icon affected timing", got)
			}
			t.Logf("T16 action=%s credited_before_artwork_return=%d late_result_delivered=false", action, sum(d, "sample"))
			reopened.close()
		})
	}
}

func TestFailedRestrictiveChangePausesAndPersists(t *testing.T) {
	l := newLab(t, "")
	l.grant()
	id := appid.Classic("target.exe", "Test", "Example")
	l.ids[1] = id
	path := filepath.Join(l.dir, "settings.json")
	if err := os.Rename(path, path+".previous"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, e := l.sup.SettingsUpdate(l.view().Rev, Patch{Change: &AppChange{Action: "exclude", ID: id.ID, Exe: id.Exe}}); e == nil || e.Code != ipc.CodeStorage {
		t.Fatal("storage error missing", e)
	}
	if !l.view().Paused || l.sup.Status().Phase != Paused || l.sup.Status().Settings != "unsaved" {
		t.Fatal("continued with unconfirmed exclusion")
	}
	l.runAt(0, repeat(1, 60))
	if l.inspected.Load() != 0 {
		t.Fatal("read while paused")
	}
	if err := os.Rename(path, path+".blocked"); err != nil {
		t.Fatal(err)
	}
	l = restart(t, l)
	if !l.view().Paused || len(l.view().Apps) != 0 || l.read("2026-12-01").Snapshot.Unified.TotalSeconds != 0 {
		t.Fatal("unsafe recovery")
	}
	l.close()
}

func TestArtworkTransientNegativeCacheTTL(t *testing.T) {
	a := newArtCacheWithStatus(func(id appid.Identity, l appid.Locator) (appid.Artwork, bool) {
		return appid.Artwork{}, l.PID == 1
	})
	srcTransient := artSource{appid.Classic("slow.exe", "", ""), appid.Locator{PID: 1, Born: 10}}
	srcPermanent := artSource{appid.Classic("none.exe", "", ""), appid.Locator{PID: 2, Born: 20}}
	before := time.Now()
	if got := a.get(t.Context(), srcTransient, 0); got != (appid.Artwork{}) {
		t.Fatalf("transient got %+v", got)
	}
	if got := a.get(t.Context(), srcPermanent, 0); got != (appid.Artwork{}) {
		t.Fatalf("permanent got %+v", got)
	}
	a.mu.Lock()
	tExp := a.items[srcTransient].expires.Sub(before)
	pExp := a.items[srcPermanent].expires.Sub(before)
	a.mu.Unlock()
	if tExp <= 5*time.Second || tExp > 20*time.Second {
		t.Fatalf("transient negative TTL = %v, want ~10s", tExp)
	}
	if pExp <= 30*time.Second || pExp > 90*time.Second {
		t.Fatalf("confirmed negative TTL = %v, want ~1m", pExp)
	}
}

func TestArtworkCacheOnlyAndPartialSlowBatch(t *testing.T) {
	fastID := appid.Classic("fast.exe", "Co", "Fast")
	slowID := appid.Classic("slow.exe", "Co", "Slow")
	cachedID := appid.Classic("cached.exe", "Co", "Cached")
	fastRaw, fastB64 := makeTestIconPNG(t, 12, 34, 56)
	cachedRaw, cachedB64 := makeTestIconPNG(t, 90, 80, 70)

	unblockSlow := make(chan struct{})
	release := sync.OnceFunc(func() { close(unblockSlow) })
	defer release()
	var helperCalls atomic.Int32

	l := newLab(t, "", func(d *Deps) {
		d.ReadArtworkStatus = func(want appid.Identity, loc appid.Locator) (appid.Artwork, bool) {
			helperCalls.Add(1)
			switch want.ID {
			case fastID.ID:
				return appid.Artwork{Label: "FastApp", PNG: fastB64}, false
			case slowID.ID:
				<-unblockSlow
				return appid.Artwork{}, true
			default:
				return appid.Artwork{}, false
			}
		}
	})
	l.waitPhase(ConsentNeeded)
	l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
	l.policy("select", fastID)
	l.policy("select", slowID)
	l.policy("select", cachedID)
	l.grant()
	// Pre-seed cachedID on disk to verify cacheOnly returns disk hits without calling helper.
	l.sup.icons.writeIfRev(l.sup.icons.revision(), cachedID.ID, cachedRaw)
	l.ids[1] = fastID
	l.ids[2] = slowID
	l.ids[3] = cachedID
	l.pushFrame(-1, 1, nil)
	l.pushFrame(0, 1, nil)
	l.pushFrame(1, 2, nil)
	l.pushFrame(2, 3, nil)
	rev := l.view().Rev

	// 1. cacheOnly=true returns disk hit immediately with zero helper calls.
	got, e := l.sup.Artwork(t.Context(), rev, []string{cachedID.ID, fastID.ID, slowID.ID}, true)
	if e != nil || len(got) != 1 || got[cachedID.ID].PNG != cachedB64 || helperCalls.Load() != 0 {
		t.Fatalf("cacheOnly fast path: e=%v calls=%d got=%+v", e, helperCalls.Load(), got)
	}

	// 2. Slow batch with 2 keys: fastID succeeds, slowID stalls until timeout ->
	// partial result for fastID is returned and persisted to icons/.
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
	defer cancel()
	got, e = l.sup.Artwork(ctx, rev, []string{fastID.ID, slowID.ID}, false)
	if e != nil || len(got) != 1 || got[fastID.ID].PNG != fastB64 || got[fastID.ID].Label != "FastApp" {
		t.Fatalf("partial slow batch: e=%v got=%+v", e, got)
	}
	if disk, err := os.ReadFile(filepath.Join(l.dir, "icons", fastID.ID+".png")); err != nil || string(disk) != string(fastRaw) {
		t.Fatalf("fastID icon not persisted on partial batch: err=%v", err)
	}

	// 3. cacheOnly=true now returns fastID from memory (with Label) and cachedID from disk.
	beforeCalls := helperCalls.Load()
	got, e = l.sup.Artwork(t.Context(), rev, []string{fastID.ID, cachedID.ID}, true)
	if e != nil || got[fastID.ID].Label != "FastApp" || got[fastID.ID].PNG != fastB64 || got[cachedID.ID].PNG != cachedB64 || helperCalls.Load() != beforeCalls {
		t.Fatalf("cacheOnly memory+disk hit: e=%v calls=%d->%d got=%+v", e, beforeCalls, helperCalls.Load(), got)
	}

	// 4. Slow batch where nothing finishes before ctx deadline returns CodeTimeout.
	ctx2, cancel2 := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel2()
	if v, e := l.sup.Artwork(ctx2, rev, []string{slowID.ID}, false); e == nil || e.Code != ipc.CodeTimeout || len(v) != 0 {
		t.Fatalf("all-timeout batch: e=%v v=%+v", e, v)
	}
	release()
	// 5. After slowID finishes with transient=true, a cached transient failure still surfaces CodeTimeout (retry=true).
	if v, e := l.sup.Artwork(t.Context(), rev, []string{slowID.ID}, false); e == nil || e.Code != ipc.CodeTimeout || !e.Retry || len(v) != 0 {
		t.Fatalf("transient helper failure should return retryable timeout: e=%+v v=%+v", e, v)
	}
	l.close()
}

func TestArtworkFallbackWhenNoLiveLocator(t *testing.T) {
	allowedID := appid.Classic("offline.exe", "Co", "Offline")
	excludedID := appid.Classic("secret.exe", "Co", "Secret")
	pkgID := appid.Package("Microsoft.WindowsTerminal_8wekyb3d8bbwe!App", "WindowsTerminal.exe")
	rawAllowed, b64Allowed := makeTestIconPNG(t, 40, 140, 220)
	rawPkg, b64Pkg := makeTestIconPNG(t, 80, 180, 90)

	var calls atomic.Int32
	l := newLab(t, "", func(d *Deps) {
		d.ReadArtworkStatus = func(want appid.Identity, loc appid.Locator) (appid.Artwork, bool) {
			calls.Add(1)
			if loc != (appid.Locator{}) {
				t.Errorf("expected zero fallback locator, got %+v", loc)
			}
			switch want.ID {
			case allowedID.ID:
				return appid.Artwork{Label: "FALLBACK-LABEL-MARK", Hint: "FALLBACK-HINT-MARK", PNG: b64Allowed}, false
			case pkgID.ID:
				return appid.Artwork{Label: "Terminal", PNG: b64Pkg}, false
			default:
				t.Errorf("unexpected fallback request for %+v", want)
				return appid.Artwork{}, false
			}
		}
	})
	l.waitPhase(ConsentNeeded)
	l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
	l.policy("select", allowedID)
	l.policy("select", pkgID)
	l.policy("exclude", excludedID)
	l.grant()
	rev := l.view().Rev

	// 1. Paused state must NEVER issue PID==0 fallback requests.
	l.pause(true)
	if got, e := l.sup.Artwork(t.Context(), l.view().Rev, []string{allowedID.ID, pkgID.ID}, false); e != nil || len(got) != 0 || calls.Load() != 0 {
		t.Fatalf("paused state triggered fallback: e=%v calls=%d got=%+v", e, calls.Load(), got)
	}
	l.pause(false)
	rev = l.view().Rev

	// 2. cacheOnly=true must NEVER issue PID==0 fallback requests.
	if got, e := l.sup.Artwork(t.Context(), rev, []string{allowedID.ID, pkgID.ID}, true); e != nil || len(got) != 0 || calls.Load() != 0 {
		t.Fatalf("cacheOnly triggered fallback: e=%v calls=%d got=%+v", e, calls.Load(), got)
	}

	// 3. Slow Recording request falls back via PID==0 for allowed apps only; excluded app is skipped.
	got, e := l.sup.Artwork(t.Context(), rev, []string{allowedID.ID, pkgID.ID, excludedID.ID}, false)
	if e != nil || len(got) != 2 || got[allowedID.ID].PNG != b64Allowed || got[pkgID.ID].PNG != b64Pkg || calls.Load() != 2 {
		t.Fatalf("fallback fetch failed: e=%v calls=%d got=%+v", e, calls.Load(), got)
	}
	if _, ok := got[excludedID.ID]; ok {
		t.Fatal("excluded app returned artwork")
	}
	if b, err := os.ReadFile(filepath.Join(l.dir, "icons", allowedID.ID+".png")); err != nil || string(b) != string(rawAllowed) {
		t.Fatalf("allowed fallback icon not persisted: err=%v", err)
	}
	if b, err := os.ReadFile(filepath.Join(l.dir, "icons", pkgID.ID+".png")); err != nil || string(b) != string(rawPkg) {
		t.Fatalf("pkg fallback icon not persisted: err=%v", err)
	}
	// Label and Hint from fallback must never persist to disk.
	checkMarkers(t, l.dir, "FALLBACK-LABEL-MARK", "FALLBACK-HINT-MARK")

	// 4. Subsequent cacheOnly hit serves from memory/disk with 0 new helper calls.
	got, e = l.sup.Artwork(t.Context(), rev, []string{allowedID.ID, pkgID.ID}, true)
	if e != nil || got[allowedID.ID].PNG != b64Allowed || got[pkgID.ID].PNG != b64Pkg || calls.Load() != 2 {
		t.Fatalf("post-fallback cacheOnly: e=%v calls=%d got=%+v", e, calls.Load(), got)
	}
	l.close()
}

func TestArtworkFallbackRevokedMidFlightNeverPersists(t *testing.T) {
	for _, action := range []string{"exclude", "pause", "scope"} {
		t.Run(action, func(t *testing.T) {
			id := appid.Classic("race.exe", "Co", "Race")
			_, b64 := makeTestIconPNG(t, 12, 99, 180)
			started := make(chan struct{})
			unblock := make(chan struct{})
			release := sync.OnceFunc(func() { close(unblock) })
			defer release()

			l := newLab(t, "", func(d *Deps) {
				d.ReadArtworkStatus = func(want appid.Identity, loc appid.Locator) (appid.Artwork, bool) {
					if want != id || loc != (appid.Locator{}) {
						t.Errorf("unexpected fallback args: %+v %+v", want, loc)
					}
					close(started)
					<-unblock
					return appid.Artwork{Label: "LateFallback", PNG: b64}, false
				}
			})
			l.waitPhase(ConsentNeeded)
			if action != "scope" {
				l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
				l.policy("select", id)
			}
			l.grant()
			if action == "scope" {
				// Seed an auto-discovered catalog app, then restart so r.locators is empty.
				l.ids[1] = id
				l.runAt(0, repeat(1, 60))
				deadline := time.Now().Add(3 * time.Second)
				for l.sup.Status().Apps != 1 {
					if time.Now().After(deadline) {
						t.Fatal("app not published")
					}
					time.Sleep(5 * time.Millisecond)
				}
				l = restart(t, l)
				// Re-attach blocking fallback reader on the restarted lab by clearing icons and testing on a fresh supervisor.
				// Simpler: just delete any prefetched icon and replace l.sup.art.read.
				_ = os.Remove(filepath.Join(l.dir, "icons", id.ID+".png"))
				l.sup.art = newArtCacheWithStatus(func(want appid.Identity, loc appid.Locator) (appid.Artwork, bool) {
					if want != id || loc != (appid.Locator{}) {
						t.Errorf("unexpected fallback args: %+v %+v", want, loc)
					}
					close(started)
					<-unblock
					return appid.Artwork{Label: "LateFallback", PNG: b64}, false
				})
			}
			rev := l.view().Rev
			done := make(chan bool, 1)
			go func() {
				v, e := l.sup.Artwork(t.Context(), rev, []string{id.ID}, false)
				done <- e != nil && len(v) == 0
			}()
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("fallback did not start")
			}
			switch action {
			case "exclude":
				l.policy("exclude", id)
			case "pause":
				l.pause(true)
			case "scope":
				l.change(Patch{Scope: &ScopePatch{Mode: settings.Selected}})
			}
			release()
			if !<-done {
				t.Fatalf("%s: late fallback result was delivered", action)
			}
			if _, err := os.Lstat(filepath.Join(l.dir, "icons", id.ID+".png")); !os.IsNotExist(err) {
				t.Fatalf("%s: late fallback persisted icon: %v", action, err)
			}
			l.close()
		})
	}
}
