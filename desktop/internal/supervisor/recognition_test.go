package supervisor

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/settings"
)

// The candidate hidden by a stronger vote within the same second must
// never escape the internal registry, even if identity lookup succeeded.
func TestContestedSecondHasNoDiscovery(t *testing.T) {
	for _, reason := range []activity.Reason{activity.ReasonExcluded, activity.ReasonLocked, activity.ReasonSleeping, activity.ReasonUnknown} {
		t.Run(fmt.Sprint(reason), func(t *testing.T) {
			hidden := appid.Classic("Hidden.exe", "Example", "Hidden")
			private := appid.Classic("Private.exe", "Example", "Private")
			_, b64PNG := makeTestIconPNG(t, 40, 80, 120)
			var hiddenRead atomic.Int32
			l := newLab(t, "", func(d *Deps) {
				d.IconPrefetchDelay = 10 * time.Millisecond
				d.ReadArtwork = func(want appid.Identity, loc appid.Locator) appid.Artwork {
					if want.ID == hidden.ID {
						hiddenRead.Add(1)
					}
					return appid.Artwork{Label: "ShouldNotPersist", PNG: b64PNG}
				}
			})
			l.waitPhase(ConsentNeeded)
			l.ids = map[uint32]appid.Identity{1: hidden, 2: private}
			l.policy("exclude", private)
			l.grant()
			l.pushFrame(-1, 1, nil)
			l.pushFrame(0, 1, nil)
			l.pushFrame(0, 2, func(f *replayStep) {
				f.sample.At = f.sample.At.Add(500 * time.Millisecond)
				f.sample.Tick += 500
				f.sample.Input += 500
				f.sample.Locked = reason == activity.ReasonLocked
				f.sample.Sleeping = reason == activity.ReasonSleeping
				f.sample.Invalid = reason == activity.ReasonUnknown
			})
			l.pushFrame(1, 0, nil)
			time.Sleep(35 * time.Millisecond)
			l = restart(t, l)
			v, d := l.view(), l.read("2026-12-01")
			if len(v.Apps) != 1 || v.Apps[0].ID != private.ID || d.Snapshot.Unified.TotalSeconds != 0 || len(d.Targets) != 0 {
				t.Fatal("loser exposed")
			}
			if hiddenRead.Load() != 0 {
				t.Fatalf("contested loser triggered ReadArtwork: %d", hiddenRead.Load())
			}
			if _, err := os.Lstat(filepath.Join(l.dir, "icons", hidden.ID+".png")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("contested loser persisted icon: %v", err)
			}
			var got activity.Reason
			for _, detail := range d.Snapshot.Details {
				if !at.Before(detail.Start) && at.Before(detail.End) {
					got = detail.Reason
				}
			}
			if got != reason {
				t.Fatal("anonymous cause", got, reason)
			}
			l.close()
			checkMarkers(t, l.dir, hidden.ID, hidden.Exe)
		})
	}
}

func checkMarkers(t *testing.T, dir string, markers ...string) {
	t.Helper()
	var transientJournalGone int
	if err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			// SQLite may unlink its rollback journal between WalkDir's
			// directory read and the callback. This is a normal commit cleanup,
			// not evidence of a partial write. We count it and verify the
			// closed database below instead of hiding other read failures.
			if errors.Is(err, os.ErrNotExist) && strings.HasSuffix(path, "-journal") {
				transientJournalGone++
				return nil
			}
			return err
		}
		if entry.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) && strings.HasSuffix(path, "-journal") {
				transientJournalGone++
				return nil
			}
			return err
		}
		for _, marker := range markers {
			utf16 := make([]byte, 0, len(marker)*2)
			for _, ch := range []byte(marker) {
				utf16 = append(utf16, ch, 0)
			}
			if strings.Contains(entry.Name(), marker) || bytes.Contains(b, []byte(marker)) || bytes.Contains(b, utf16) {
				t.Fatal("synthetic marker persisted in", entry.Name())
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if transientJournalGone > 0 {
		t.Logf("SQLite rollback journal disappeared during active-directory scan: %d", transientJournalGone)
	}
}

func checkDatabaseRoundTrip(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, "ohmytai.db")
	s, err := activity.Open(path, activity.Rules{})
	if err != nil {
		t.Fatal("reopen database", err)
	}
	r, err := s.Day(t.Context(), at, activity.Unified)
	if err != nil {
		_ = s.Close()
		t.Fatal("read committed database", err)
	}
	if r.TotalSeconds != 60 || len(r.Timeline) == 0 {
		_ = s.Close()
		t.Fatalf("committed transaction lost after close: total=%d timeline=%d", r.TotalSeconds, len(r.Timeline))
	}
	if err := s.Close(); err != nil {
		t.Fatal("close reopened database", err)
	}
}

func authorizedScope() settings.Settings {
	s := settings.Default()
	s.Consent = settings.Consent{Granted: true, TextVersion: settings.ConsentTextVersion, At: at.Format(time.RFC3339)}
	s.Paused = false
	return s
}

func TestRegistryEpochBoundLookup(t *testing.T) {
	id := appid.Classic("one.exe", "Company", "First")
	other := appid.Classic("one.exe", "Company", "Second")
	unknown := appid.Classic("one.exe", "", "")
	calls := 0
	kind := id
	s := authorizedScope()
	s.Apps = []settings.App{
		{ID: other.ID, Exe: other.Exe, Name: "Excluded", Category: "Other", Policy: "Exclude", Source: "user"},
		{Exe: "legacy.exe", Name: "OMT-Excluded", Category: "Other", Policy: "Standard", Source: "user"},
	}
	inspect := func(p appid.Process) (appid.Identity, appid.Locator) { calls++; return kind, p.Locator }
	r := newRegistry(s, inspect, nil)
	f := collector.Foreground{Executable: "one.exe"}
	f.PID = 1
	f.Born = 1
	key, _ := r.resolve(f)
	for w := range 1000 {
		f.HWND = uintptr(w)
		if got, _ := r.resolve(f); got != key || got == "" {
			t.Fatal("window split")
		}
	}
	if calls != 1 {
		t.Fatal("repeated identity lookup", calls)
	}
	kind = other
	f.Born = 2
	for _, candidate := range []appid.Identity{other, unknown, appid.Classic("one.exe", "Company", ""), appid.Package("Family!Other", "one.exe")} {
		kind = candidate
		name, rule := r.resolve(f)
		if name != r.stopped || rule.Policy != activity.Exclude || name == "OMT-Excluded" || strings.Contains(name, candidate.ID) {
			t.Fatal("unverified exclusion")
		}
	}
	if len(r.verified) != 1 || len(r.pending) != 1 || len(r.locators) != 1 || len(r.confirmed) != 0 {
		t.Fatal("blocked identity was cached or published")
	}
	kind = id
	for pid := uint32(2); pid < 600; pid++ {
		f.PID = pid
		r.resolve(f)
		if len(r.verified) > 128 || len(r.locators) > 256 {
			t.Fatal("unbounded cache")
		}
	}
	s.Consent = settings.Consent{}
	r = newRegistry(s, inspect, nil)
	if key, _ := r.resolve(f); key != "" || len(r.pending) != 0 || len(r.locators) != 0 {
		t.Fatal("ungranted admission")
	}
	t.Log("T06/T08/T12/T16 same_process_lookups_per_1001_frames=1 denied_cached=0 pid_reuse_leak=0")
}

func TestMovePortableAndRetainUserPreferences(t *testing.T) {
	l := newLab(t, "")
	l.grant()
	one := appid.Classic("Portable.exe", "", "")
	l.ids[1] = one
	l.runAt(0, repeat(1, 60))
	l = restart(t, l)
	l.change(Patch{Change: &AppChange{Action: "edit", ID: one.ID, Exe: one.Exe, Name: "随身编辑器", Category: "Study"}})
	l.ids[5] = appid.Classic("PORTABLE.EXE", "", "")
	l.runAt(80, repeat(5, 60))
	l = restart(t, l)
	d := l.read("2026-12-01")
	if len(l.view().Apps) != 1 || sum(d, "随身编辑器") != 120 || len(d.Snapshot.AppsRanking) != 1 ||
		d.Snapshot.Unified.CategorySeconds[activity.Other] != 60 || d.Snapshot.Unified.CategorySeconds[activity.Study] != 60 {
		t.Fatal("move or edit split identity or rewrote history")
	}
	l.policy("exclude", one)
	l.ids[6] = appid.Classic("portable.exe", "New Metadata", "Portable")
	l.runAt(160, repeat(6, 60))
	l = restart(t, l)
	if len(l.view().Apps) != 1 || sum(l.read("2026-12-01"), "随身编辑器") != 120 {
		t.Fatal("basename exclusion bypassed")
	}
	l.close()
	t.Log("T03/T09 portable_first=60 reopened=60 renamed_total=120 prior_other=60 later_study=60 missing_preference=0 post_move_exclusion_leak=0")
}

func checkDatabaseTables(t *testing.T, dir string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "ohmytai.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if len(tables) != 1 || tables[0] != "spans" {
		t.Fatalf("unexpected sqlite tables: %v", tables)
	}
}

func makeTestIconPNG(t *testing.T, r, g, b uint8) ([]byte, string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	return raw, base64.StdEncoding.EncodeToString(raw)
}

func TestTransientMarkersNeverPersist(t *testing.T) {
	markers := []string{"DIR-MARK-355", "FILENAME-MARK-355", "TITLE-MARK-355", "URL-MARK-355", "DESC-MARK-355", "PRODUCT-MARK-355", "AUMID-MARK-355", "987654321"}
	var img []uint16
	for _, b := range []byte("C:\\" + markers[0] + "\\" + markers[1] + "\\synthetic.exe\x00") {
		img = append(img, uint16(b))
	}
	id := appid.Classic("synthetic.exe", markers[2], "https://example.invalid/"+markers[3])
	pkgID := appid.Package("Publisher."+markers[6]+"!App", "store.exe")
	rawPNG, b64PNG := makeTestIconPNG(t, 24, 120, 210)
	var logs bytes.Buffer
	var artCalls atomic.Int32
	l := newLab(t, "", func(d *Deps) {
		d.Inspect = func(p appid.Process) (appid.Identity, appid.Locator) {
			if p.PID == 987654321 {
				return pkgID, p.Locator
			}
			if len(p.Image) == 0 {
				t.Error("missing synthetic path")
			}
			return id, p.Locator
		}
		d.ReadArtwork = func(want appid.Identity, loc appid.Locator) appid.Artwork {
			artCalls.Add(1)
			return appid.Artwork{Label: markers[4], PNG: b64PNG, Hint: markers[5]}
		}
		d.Logf = func(f string, args ...any) { fmt.Fprintf(&logs, f, args...) }
	})
	l.grant()
	for sec := -1; sec <= 60; sec++ {
		l.pushFrame(sec, 1, func(step *replayStep) { step.image = img })
	}
	deadline := time.Now().Add(3 * time.Second)
	for l.sup.Status().Apps != 1 {
		if time.Now().After(deadline) {
			t.Fatal("no publication")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// First Artwork call fetches live Label/Hint/PNG and persists only icons/<key>.png.
	data, e := l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, false)
	if e != nil || data[id.ID].Label != markers[4] || data[id.ID].Hint != markers[5] || data[id.ID].PNG != b64PNG {
		t.Fatal("metadata not exercised", e, data)
	}
	if artCalls.Load() != 1 {
		t.Fatalf("expected 1 artwork call, got %d", artCalls.Load())
	}
	iconPath := filepath.Join(l.dir, "icons", id.ID+".png")
	diskBytes, err := os.ReadFile(iconPath)
	if err != nil || !bytes.Equal(diskBytes, rawPNG) {
		t.Fatalf("expected persisted PNG at %s, err=%v", iconPath, err)
	}
	// Markers (path, title, URL, Label, Hint, raw AUMID, PID) must NEVER persist anywhere on disk.
	checkMarkers(t, l.dir, markers...)

	// Paused state: reads cached PNG from icons/<key>.png without calling ReadArtwork or returning Label/Hint.
	l.pause(true)
	pausedData, e := l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, false)
	if e != nil || pausedData[id.ID].PNG != b64PNG || pausedData[id.ID].Label != "" || pausedData[id.ID].Hint != "" {
		t.Fatalf("paused cached artwork: e=%v data=%+v", e, pausedData)
	}
	if artCalls.Load() != 1 {
		t.Fatalf("paused must not call ReadArtwork, got %d", artCalls.Load())
	}

	// Corrupt disk icon degrades silently without triggering storage_error and removes the bad file.
	if err := os.WriteFile(iconPath, []byte("not-a-valid-png"), 0o600); err != nil {
		t.Fatal(err)
	}
	corruptData, e := l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, false)
	if e != nil || len(corruptData) != 0 {
		t.Fatalf("corrupt icon should degrade silently: e=%v data=%+v", e, corruptData)
	}
	if _, err := os.Lstat(iconPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("corrupt icon was not cleaned up: %v", err)
	}
	if ph := l.sup.Status().Phase; ph != Paused {
		t.Fatalf("corrupt icon altered phase: %s", ph)
	}

	// Resume, restore cache, then verify rename + exclude deletes icons/<key>.png immediately.
	l.pause(false)
	l.pushFrame(61, 1, func(step *replayStep) { step.image = img })
	l.pushFrame(62, 1, func(step *replayStep) { step.image = img })
	data, e = l.sup.Artwork(t.Context(), l.view().Rev, []string{id.ID}, false)
	if e != nil || data[id.ID].PNG != b64PNG {
		t.Fatalf("re-fetch after corrupt cleanup: e=%v data=%+v", e, data)
	}
	if _, err := os.Lstat(iconPath); err != nil {
		t.Fatalf("icon not recreated after re-fetch: %v", err)
	}
	l.change(Patch{Change: &AppChange{Action: "edit", ID: id.ID, Exe: id.Exe, Name: "本机别名", Category: "Other"}})
	d := l.read("2026-12-01")
	if sum(d, "本机别名") < 60 || len(l.view().Apps) != 1 {
		t.Fatal("history identity", sum(d, "本机别名"))
	}
	// Exclude must immediately remove icons/<key>.png and clear memory cache.
	l.policy("exclude", id)
	if _, err := os.Lstat(iconPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("excluded app icon still present: %v", err)
	}
	out, err := json.Marshal([]any{l.view(), l.sup.Status(), d})
	if err != nil {
		t.Fatal(err)
	}
	l.close()
	checkDatabaseTables(t, l.dir)
	checkMarkers(t, l.dir, markers...)
	for _, marker := range markers {
		if bytes.Contains(out, []byte(marker)) || strings.Contains(logs.String(), marker) {
			t.Fatal("marker in status, log, settings view or V2 export:", marker)
		}
	}
	t.Logf("T15 markers=%d persisted_in_utf8_or_utf16=0 public_settings=0 status=0 v2=0 logs=0 controlled_icon_cache=true alias_count=1", len(markers))
}
