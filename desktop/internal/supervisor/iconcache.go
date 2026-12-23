package supervisor

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/settings"
)

const (
	defaultIconMaxFiles     = 384
	defaultIconRefreshAfter = 14 * 24 * time.Hour
)

// iconStore manages re-encoded PNG icon files in <dataDir>/icons/<key>.png.
// Every method degrades silently on I/O, ACL or corruption errors and never
// triggers storage_error or interrupts capture.
type iconStore struct {
	layout       paths.Layout
	enabled      bool
	user         string
	maxFiles     int
	refreshAfter time.Duration
	now          func() time.Time

	mu  sync.Mutex
	rev uint64
}

func newIconStore(dir, user string, maxFiles int, refreshAfter time.Duration, now func() time.Time) *iconStore {
	if maxFiles <= 0 {
		maxFiles = defaultIconMaxFiles
	}
	if refreshAfter <= 0 {
		refreshAfter = defaultIconRefreshAfter
	}
	if now == nil {
		now = time.Now
	}
	s := &iconStore{user: user, maxFiles: maxFiles, refreshAfter: refreshAfter, now: now}
	if dir == "" {
		return s
	}
	clean := filepath.Clean(dir)
	if !filepath.IsAbs(clean) || filepath.Base(clean) != "icons" {
		return s
	}
	l := paths.In(filepath.Dir(clean))
	if l.Icons != clean {
		return s
	}
	s.layout = l
	s.enabled = true
	return s
}

func (c *iconStore) revision() uint64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rev
}

func (c *iconStore) bump() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.rev++
	c.mu.Unlock()
}

func (c *iconStore) stale(mod time.Time) bool {
	if c == nil || mod.IsZero() {
		return false
	}
	return c.now().Sub(mod) >= c.refreshAfter
}

// read loads a verified PNG from icons/<key>.png. Corrupt regular files are
// silently removed; symlinks, reparse points or I/O errors degrade silently.
func (c *iconStore) read(key string) ([]byte, time.Time, bool) {
	if c == nil || !c.enabled || !appid.ValidKey(key) {
		return nil, time.Time{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	done, exists, err := paths.HoldExistingIcons(c.layout, c.user)
	if err != nil || !exists {
		return nil, time.Time{}, false
	}
	defer done()
	name := key + ".png"
	raw, mod, err := paths.ReadPrivateFile(c.layout.Icons, name, c.user, appid.MaxIconBytes)
	if errors.Is(err, paths.ErrTooLarge) {
		_ = paths.RemovePrivateFile(c.layout.Icons, name, c.user)
		return nil, time.Time{}, false
	}
	if err != nil {
		return nil, time.Time{}, false
	}
	if !appid.ValidatePNG(raw) {
		_ = paths.RemovePrivateFile(c.layout.Icons, name, c.user)
		return nil, time.Time{}, false
	}
	return raw, mod, true
}

// writeIfRev atomically writes icons/<key>.png only when rev still matches
// (preventing a stale in-flight fetch from recreating an excluded app's icon).
func (c *iconStore) writeIfRev(rev uint64, key string, raw []byte) bool {
	if c == nil || !c.enabled || !appid.ValidKey(key) || !appid.ValidatePNG(raw) {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rev != rev {
		return false
	}
	done, err := paths.HoldIcons(c.layout, c.user)
	if err != nil {
		return false
	}
	defer done()
	name := key + ".png"
	if paths.VerifyExistingFile(c.layout.Icons, name, c.user) != nil {
		return false
	}
	if settings.WriteAtomic(filepath.Join(c.layout.Icons, name), raw) != nil {
		return false
	}
	c.pruneLocked()
	return true
}

// touchIfRev updates mtime after a lazy refresh confirms identical PNG bytes.
func (c *iconStore) touchIfRev(rev uint64, key string) bool {
	if c == nil || !c.enabled || !appid.ValidKey(key) {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rev != rev {
		return false
	}
	done, exists, err := paths.HoldExistingIcons(c.layout, c.user)
	if err != nil || !exists {
		return false
	}
	defer done()
	return paths.TouchPrivateFile(c.layout.Icons, key+".png", c.user, c.now()) == nil
}

// delete bumps the icon revision and removes any cached PNGs for keys.
func (c *iconStore) delete(keys ...string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rev++
	if !c.enabled || len(keys) == 0 {
		return
	}
	done, exists, err := paths.HoldExistingIcons(c.layout, c.user)
	if err != nil || !exists {
		return
	}
	defer done()
	for _, key := range keys {
		if !appid.ValidKey(key) {
			continue
		}
		_ = paths.RemovePrivateFile(c.layout.Icons, key+".png", c.user)
	}
}

func (c *iconStore) pruneLocked() {
	entries, err := os.ReadDir(c.layout.Icons)
	if err != nil {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	var icons []item
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") && strings.Contains(name, ".tmp-") {
			_ = paths.RemovePrivateFile(c.layout.Icons, name, c.user)
			continue
		}
		if !strings.HasSuffix(name, ".png") || !e.Type().IsRegular() {
			continue
		}
		if !appid.ValidKey(strings.TrimSuffix(name, ".png")) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		icons = append(icons, item{name: name, mod: info.ModTime()})
	}
	if len(icons) <= c.maxFiles {
		return
	}
	slices.SortFunc(icons, func(a, b item) int {
		return cmp.Or(a.mod.Compare(b.mod), strings.Compare(a.name, b.name))
	})
	for i := range len(icons) - c.maxFiles {
		_ = paths.RemovePrivateFile(c.layout.Icons, icons[i].name, c.user)
	}
}

// iconAllowed mirrors registry.lookup: only authorized, allowed rows that are
// not blocked by an explicit or basename-wide exclusion may read/write icons.
func iconAllowed(set settings.Settings, row settings.App) bool {
	if !set.Authorized() || !set.Allowed(row) {
		return false
	}
	key := row.Key()
	if !appid.ValidKey(key) {
		return false
	}
	if row.Exe != "" {
		exe := appid.Canonical(row.Exe)
		for _, other := range set.Apps {
			if other.Policy == "Exclude" && other.Exe != "" && appid.Canonical(other.Exe) == exe {
				okind := other.Key()[0]
				if okind == 'x' || okind != key[0] {
					return false
				}
			}
		}
	}
	return true
}

func disallowedIconKeys(before, after settings.Settings) []string {
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if appid.ValidKey(k) && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	allowedAfter := map[string]bool{}
	for _, row := range after.Apps {
		if iconAllowed(after, row) {
			allowedAfter[row.Key()] = true
		} else {
			add(row.Key())
		}
	}
	for _, row := range before.Apps {
		if !allowedAfter[row.Key()] {
			add(row.Key())
		}
	}
	return out
}
