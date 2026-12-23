package launch

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type settleRig struct {
	t      *testing.T
	dir    string
	self   string
	home   string
	log    []string
	runVal string
	runSZ  bool
	runHas bool
	asked  int
	warned int
	startA string
	d      settleDeps
}

func newSettleRig(t *testing.T, selfBody, homeBody string) *settleRig {
	t.Helper()
	dir := t.TempDir()
	r := &settleRig{
		t:    t,
		dir:  dir,
		self: filepath.Join(dir, "unpacked", "OhMyTai.exe"),
		home: filepath.Join(dir, "home", "OhMyTai.exe"),
	}
	if err := os.MkdirAll(filepath.Dir(r.self), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.self, []byte(selfBody), 0o700); err != nil {
		t.Fatal(err)
	}
	if homeBody != "" {
		if err := os.MkdirAll(filepath.Dir(r.home), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.home, []byte(homeBody), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r.d = settleDeps{
		Self:         r.self,
		Home:         r.home,
		SamePath:     func(a, b string) bool { return strings.EqualFold(a, b) },
		SameFile:     os.SameFile,
		Lock:         func() (func(), bool, error) { r.log = append(r.log, "lock"); return func() {}, true, nil },
		Version:      func(string) (uint64, bool) { return 10, true },
		AskDowngrade: func() bool { r.asked++; r.log = append(r.log, "ask"); return false },
		Running:      func() bool { return false },
		BgOtherPath:  func(string) bool { return false },
		EndRunning: func(allow bool) bool {
			if !allow {
				r.log = append(r.log, "end-other")
				return true
			}
			r.log = append(r.log, "end")
			// Nothing that runs may be touched before the new file is complete.
			if b, err := os.ReadFile(r.home + ".new"); err != nil || string(b) != selfBody {
				t.Errorf("ended the old version with %q staged: %v", b, err)
			}
			return true
		},
		WarnNotEnded: func() { r.warned++; r.log = append(r.log, "warn") },
		Replace: func(newP, homeP string) error {
			r.log = append(r.log, "replace")
			return os.Rename(newP, homeP)
		},
		ReadRun: func() (string, bool, bool, error) {
			return r.runVal, r.runSZ, r.runHas, nil
		},
		WriteRun: func(home string) error {
			r.log = append(r.log, "run-write")
			r.runVal = `"` + home + `" --background`
			r.runSZ, r.runHas = true, true
			return nil
		},
		Shortcut: func(string) error { r.log = append(r.log, "shortcut"); return nil },
		Start: func(_, arg string) (uint32, error) {
			r.startA = arg
			r.log = append(r.log, "start:"+arg)
			return 42, nil
		},
		AllowFG: func(uint32) { r.log = append(r.log, "fg") },
		Clean:   cleanHomeFiles,
	}
	return r
}

func TestSettleFirstTime(t *testing.T) {
	r := newSettleRig(t, "new-bin", "")
	r.runVal, r.runSZ, r.runHas = `"C:\Old\OhMyTai.exe" --background`, true, true
	r.d.Running = func() bool { return true }
	done, code := settle(r.d)
	if !done || code != ExitOK {
		t.Fatalf("got done=%v code=%d", done, code)
	}
	got, err := os.ReadFile(r.home)
	if err != nil || string(got) != "new-bin" {
		t.Fatalf("home=%q err=%v", got, err)
	}
	if _, err := os.Stat(r.home + ".new"); !os.IsNotExist(err) {
		t.Fatal("leftover .new")
	}
	want := []string{"lock", "end", "replace", "run-write", "shortcut", "start:--settled=first", "fg"}
	if !slices.Equal(r.log, want) {
		t.Fatalf("order %v, want %v", r.log, want)
	}
}

func TestSettleUpdateOrderAndNoShortcut(t *testing.T) {
	r := newSettleRig(t, "v2", "v1")
	r.d.Version = func(p string) (uint64, bool) {
		if p == r.self {
			return 20, true
		}
		return 10, true
	}
	r.runVal, r.runSZ, r.runHas = `"C:\Old\OhMyTai.exe" --background`, true, true
	r.d.Running = func() bool { return true }
	done, code := settle(r.d)
	if !done || code != ExitOK {
		t.Fatalf("got done=%v code=%d", done, code)
	}
	want := []string{"lock", "end", "replace", "run-write", "start:--settled=update", "fg"}
	if !slices.Equal(r.log, want) {
		t.Fatalf("order %v, want %v", r.log, want)
	}
}

func TestSettleSameBytes(t *testing.T) {
	r := newSettleRig(t, "same", "same")
	r.d.Running = func() bool { return true }
	done, code := settle(r.d)
	if !done || code != ExitOK || r.startA != "--settled" {
		t.Fatalf("got done=%v code=%d arg=%q", done, code, r.startA)
	}
	if want := []string{"lock", "start:--settled", "fg"}; !slices.Equal(r.log, want) {
		t.Fatalf("order %v, want %v", r.log, want)
	}
}

// Home stays as it is, but a copy from another folder runs in its place.
func TestSettleOpensHomeInsteadOfAnotherCopy(t *testing.T) {
	for _, home := range []string{"same", "newer"} {
		r := newSettleRig(t, "same", home)
		r.d.Version = func(p string) (uint64, bool) { return map[string]uint64{r.self: 10, r.home: 20}[p], true }
		r.d.AskDowngrade = func() bool { return false }
		r.d.BgOtherPath = func(string) bool { return true }
		if done, code := settle(r.d); !done || code != ExitOK || !slices.Equal(r.log, []string{"lock", "end-other", "start:--settled", "fg"}) {
			t.Fatalf("%s: done=%v code=%d log=%v", home, done, code, r.log)
		}
		r.log = nil
		r.d.EndRunning = func(bool) bool { return false }
		if done, code := settle(r.d); !done || code != ExitActivateErr || !slices.Equal(r.log, []string{"lock", "warn"}) {
			t.Fatalf("%s, not ended: done=%v code=%d log=%v", home, done, code, r.log)
		}
	}
}

func TestSettleOlderNoAndYes(t *testing.T) {
	r := newSettleRig(t, "old", "new")
	r.d.Version = func(p string) (uint64, bool) {
		if p == r.self {
			return 10, true
		}
		return 20, true
	}
	r.d.AskDowngrade = func() bool { r.asked++; return false }
	if done, code := settle(r.d); !done || code != ExitOK || r.asked != 1 || r.startA != "--settled" {
		t.Fatalf("no: done=%v code=%d asked=%d arg=%q", done, code, r.asked, r.startA)
	}
	if b, _ := os.ReadFile(r.home); string(b) != "new" {
		t.Fatal("home replaced on No")
	}

	r.log, r.asked = nil, 0
	r.d.AskDowngrade = func() bool { r.asked++; return true }
	// The page would call it a new version, so it says nothing.
	if done, code := settle(r.d); !done || code != ExitOK || r.asked != 1 || r.startA != "--settled" {
		t.Fatalf("yes: done=%v code=%d asked=%d arg=%q", done, code, r.asked, r.startA)
	}
	if b, _ := os.ReadFile(r.home); string(b) != "old" {
		t.Fatal("home not replaced on Yes")
	}
}

func TestSettleMissingVersionCountsAsOlder(t *testing.T) {
	// Home unreadable version -> update without asking.
	r := newSettleRig(t, "self", "home")
	r.d.Version = func(p string) (uint64, bool) { return 10, p == r.self }
	if done, code := settle(r.d); !done || code != ExitOK || r.asked != 0 || r.startA != "--settled=update" {
		t.Fatalf("home missing ver: done=%v code=%d asked=%d arg=%q", done, code, r.asked, r.startA)
	}
	// Self unreadable version -> home is newer -> ask.
	r = newSettleRig(t, "self", "home")
	r.d.Version = func(p string) (uint64, bool) { return 10, p == r.home }
	if done, code := settle(r.d); !done || code != ExitOK || r.asked != 1 || r.startA != "--settled" {
		t.Fatalf("self missing ver: done=%v code=%d asked=%d arg=%q", done, code, r.asked, r.startA)
	}
}

func TestSettleFailuresAndEdges(t *testing.T) {
	// Write fails before touching anything running.
	r := newSettleRig(t, "new", "")
	r.d.Home = filepath.Join(r.dir, "file-not-dir", "OhMyTai.exe")
	_ = os.WriteFile(filepath.Dir(r.d.Home), []byte("x"), 0o600)
	r.d.Running = func() bool { r.log = append(r.log, "running"); return true }
	if done, _ := settle(r.d); done || slices.Contains(r.log, "end") {
		t.Fatalf("write fail touched running: done=%v log=%v", done, r.log)
	}

	// Old one does not end -> remove .new, warn, exit non-zero.
	r = newSettleRig(t, "new", "old")
	r.d.Running = func() bool { return true }
	r.d.EndRunning = func(bool) bool { return false }
	if done, code := settle(r.d); !done || code != ExitActivateErr || r.warned != 1 {
		t.Fatalf("not ended: done=%v code=%d warned=%d", done, code, r.warned)
	}
	if _, err := os.Stat(r.home + ".new"); !os.IsNotExist(err) {
		t.Fatal("leftover .new after failed stop")
	}

	// Replace fails after old ended -> fall back to present folder, no run-write.
	r = newSettleRig(t, "new", "old")
	r.runVal, r.runSZ, r.runHas = `"C:\Old\OhMyTai.exe" --background`, true, true
	r.d.Running = func() bool { return true }
	r.d.Replace = func(string, string) error { return errors.New("busy") }
	if done, _ := settle(r.d); done || !slices.Equal(r.log, []string{"lock", "end"}) {
		t.Fatalf("replace fail: done=%v log=%v", done, r.log)
	}
	if _, err := os.Stat(r.home + ".new"); !os.IsNotExist(err) {
		t.Fatal("leftover .new after a failed replace")
	}

	// No shortcut -> it opens, and the page does not point to the Start menu.
	r = newSettleRig(t, "new", "")
	r.d.Shortcut = func(string) error { return errors.New("no shell") }
	if done, code := settle(r.d); !done || code != ExitOK || r.startA != "--settled" {
		t.Fatalf("no shortcut: done=%v code=%d arg=%q", done, code, r.startA)
	}

	// Start fails -> fall back to present folder.
	r = newSettleRig(t, "new", "")
	r.d.Start = func(string, string) (uint32, error) { return 0, errors.New("no exec") }
	if done, _ := settle(r.d); done {
		t.Fatal("start fail should fall back")
	}

	// Second double click -> quiet exit 0.
	r = newSettleRig(t, "new", "")
	r.d.Lock = func() (func(), bool, error) { return nil, false, nil }
	if done, code := settle(r.d); !done || code != ExitOK {
		t.Fatalf("locked: done=%v code=%d", done, code)
	}

	// Entry of another form or REG_EXPAND_SZ -> untouched.
	for _, tc := range []struct {
		val string
		sz  bool
	}{
		{`"C:\Old\OhMyTai.exe" --background --extra`, true},
		{`"C:\Old\OhMyTai.exe" --background`, false},
	} {
		r = newSettleRig(t, "new", "old")
		r.runVal, r.runSZ, r.runHas = tc.val, tc.sz, true
		settle(r.d)
		if r.runVal != tc.val || slices.Contains(r.log, "run-write") {
			t.Fatalf("touched foreign run value %q (sz=%v)", tc.val, tc.sz)
		}
	}

	// Already home with background of another path -> end other, clean .old/.new, fall through.
	r = newSettleRig(t, "same", "same")
	r.d.Self = r.home
	_ = os.WriteFile(r.home+".old", []byte("x"), 0o600)
	_ = os.WriteFile(r.home+".new", []byte("x"), 0o600)
	r.d.BgOtherPath = func(string) bool { return true }
	if done, _ := settle(r.d); done || !slices.Equal(r.log, []string{"end-other"}) {
		t.Fatalf("isHome other bg: done=%v log=%v", done, r.log)
	}
	if _, err := os.Stat(r.home + ".old"); !os.IsNotExist(err) {
		t.Fatal(".old not cleaned")
	}
	if _, err := os.Stat(r.home + ".new"); !os.IsNotExist(err) {
		t.Fatal(".new not cleaned")
	}
}

func TestReplaceWithRetryHomeInUseAndRollback(t *testing.T) {
	dir := t.TempDir()
	newP := filepath.Join(dir, "OhMyTai.exe.new")
	homeP := filepath.Join(dir, "OhMyTai.exe")
	_ = os.WriteFile(newP, []byte("new"), 0o600)
	_ = os.WriteFile(homeP, []byte("old"), 0o600)
	now := time.Unix(0, 0)
	// Direct replace blocked (home in use), rename to .old then replace succeeds.
	err := replaceWithRetry(newP, homeP, func(src, dst string, wt bool) error {
		if src == newP && dst == homeP {
			if _, err := os.Stat(homeP); err == nil {
				return errors.New("in use")
			}
		}
		return os.Rename(src, dst)
	}, func(d time.Duration) { now = now.Add(d) }, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(homeP); string(b) != "new" {
		t.Fatalf("home=%q", b)
	}

	// Second step fails -> .old is restored to home.
	_ = os.WriteFile(newP, []byte("newer"), 0o600)
	now = time.Unix(0, 0)
	err = replaceWithRetry(newP, homeP, func(src, dst string, wt bool) error {
		if src == newP && dst == homeP {
			return errors.New("denied")
		}
		return os.Rename(src, dst)
	}, func(d time.Duration) { now = now.Add(d) }, func() time.Time { return now })
	if err == nil {
		t.Fatal("expected error")
	}
	if b, _ := os.ReadFile(homeP); string(b) != "new" {
		t.Fatalf("rollback failed: home=%q", b)
	}
}
