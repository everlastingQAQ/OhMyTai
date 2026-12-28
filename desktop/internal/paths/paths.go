// Package paths locates %LOCALAPPDATA%\OhMyTai and creates it with a
// protected DACL (current user and SYSTEM only, inherited by children;
// 01-design §9.5). An existing directory is never re-permissioned.
package paths

import (
	"errors"
	"path/filepath"
	"strings"
	"time"
)

// Layout is every path the background uses.
type Layout struct {
	Dir, DB, Lock, Settings, Categories, Names, Look, State, Logs, Icons, WebView2, Backups, Unreadable string
	// Corrections is what the user corrected by hand, beside the names.
	Corrections string
	// Suggestions are the apps not to be offered a category again.
	Suggestions string
	// Sites is the website settings; Browser holds what a browser loads for
	// them.
	Sites, Browser string
	// SiteIcons holds the sites' own icons.
	SiteIcons string
	// Language is the user's choice of language.
	Language string
}

// In returns the layout under dir.
func In(dir string) Layout {
	return Layout{Dir: dir, DB: filepath.Join(dir, "ohmytai.db"), Lock: filepath.Join(dir, "instance.lock"),
		Settings: filepath.Join(dir, "settings.json"), Categories: filepath.Join(dir, "categories.json"), Names: filepath.Join(dir, "names.json"), Corrections: filepath.Join(dir, "corrections.json"), Suggestions: filepath.Join(dir, "suggestions.json"), Look: filepath.Join(dir, "look.json"), State: filepath.Join(dir, "state"), Logs: filepath.Join(dir, "logs"), Icons: filepath.Join(dir, "icons"), WebView2: filepath.Join(dir, "WebView2"), Backups: filepath.Join(dir, "backups"), Unreadable: filepath.Join(dir, "unreadable"), Sites: filepath.Join(dir, "sites.json"), Browser: filepath.Join(dir, "browser"), SiteIcons: filepath.Join(dir, "siteicons"), Language: filepath.Join(dir, "language.json")}
}

// ErrUnsafe intentionally carries no path or account details.
var ErrUnsafe = errors.New("paths: private storage could not be verified")

// ErrTooLarge reports a verified regular file that is empty or exceeds the caller's bound.
var ErrTooLarge = errors.New("paths: private file exceeds size limit")

// HoldRoot creates or verifies only the common directory for instance.lock.
// Other shared data stays untouched until this process owns that lock.
func HoldRoot(l Layout, user string) (func(), error) { return hold(l, user, []string{l.Dir}) }

// HoldData pins the checked directories against renames until release.
// The UI has its own guard and does not inspect any database or settings file.
// Icons is intentionally excluded so icon cache problems never fail storage checks.
func HoldData(l Layout, user string) (func(), error) {
	return hold(l, user, []string{l.Dir, l.State, l.Logs, l.WebView2})
}

// HoldUI pins just the root and browser profile for the window process.
func HoldUI(l Layout, user string) (func(), error) { return hold(l, user, []string{l.Dir, l.WebView2}) }

// HoldIcons creates or verifies the private icons directory with the same ACL
// and redirection checks as HoldData, without coupling it to core storage errors.
func HoldIcons(l Layout, user string) (func(), error) {
	return hold(l, user, []string{l.Dir, l.Icons})
}

// HoldExistingIcons pins l.Dir and an already-existing l.Icons without creating
// l.Icons when absent.
func HoldExistingIcons(l Layout, user string) (func(), bool, error) {
	return holdExisting(l, user, l.Icons)
}

// HoldSiteIcons and HoldExistingSiteIcons are the same for l.SiteIcons.
func HoldSiteIcons(l Layout, user string) (func(), error) {
	return hold(l, user, []string{l.Dir, l.SiteIcons})
}

func HoldExistingSiteIcons(l Layout, user string) (func(), bool, error) {
	return holdExisting(l, user, l.SiteIcons)
}

func holdExisting(l Layout, user, dir string) (func(), bool, error) {
	if !filepath.IsAbs(l.Dir) || filepath.Clean(l.Dir) != l.Dir || l != In(l.Dir) {
		return nil, false, ErrUnsafe
	}
	rootDone, err := pinDir(l.Dir, user, true)
	if err != nil {
		return nil, false, ErrUnsafe
	}
	iconsDone, exists, err := pinExistingDir(dir, user)
	if err != nil || !exists {
		rootDone()
		if err != nil {
			return nil, exists, ErrUnsafe
		}
		return nil, false, nil
	}
	return func() {
		iconsDone()
		rootDone()
	}, true, nil
}

func safeChild(dir, name string) (string, bool) {
	clean := filepath.Clean(dir)
	if !filepath.IsAbs(clean) || clean != dir || name == "" || name == "." || name == ".." ||
		filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return "", false
	}
	full := filepath.Join(clean, name)
	if filepath.Dir(full) != clean {
		return "", false
	}
	return full, true
}

// ReadPrivateFile opens dir/name without following links or reparse points,
// verifies it is a private regular file inside dir, and reads at most maxBytes.
func ReadPrivateFile(dir, name, user string, maxBytes int64) ([]byte, time.Time, error) {
	full, ok := safeChild(dir, name)
	if !ok || maxBytes <= 0 {
		return nil, time.Time{}, ErrUnsafe
	}
	return readPrivateFile(full, user, maxBytes)
}

// VerifyExistingFile checks that dir/name is either absent or a safe regular
// private file inside dir.
func VerifyExistingFile(dir, name, user string) error {
	full, ok := safeChild(dir, name)
	if !ok {
		return ErrUnsafe
	}
	if err := verifyExisting(full, user); err != nil {
		return ErrUnsafe
	}
	return nil
}

// RemovePrivateFile deletes dir/name only when it is a verified regular private
// file inside dir (or already absent).
func RemovePrivateFile(dir, name, user string) error {
	full, ok := safeChild(dir, name)
	if !ok {
		return ErrUnsafe
	}
	return removePrivateFile(full, user)
}

// TouchPrivateFile updates the modification time of an existing verified regular
// private file inside dir.
func TouchPrivateFile(dir, name, user string, at time.Time) error {
	full, ok := safeChild(dir, name)
	if !ok {
		return ErrUnsafe
	}
	return touchPrivateFile(full, user, at)
}

func Ensure(l Layout, user string) error {
	release, err := HoldData(l, user)
	if err != nil {
		return err
	}
	release()
	return nil
}

func hold(l Layout, user string, dirs []string) (func(), error) {
	if !filepath.IsAbs(l.Dir) || filepath.Clean(l.Dir) != l.Dir || l != In(l.Dir) {
		return nil, ErrUnsafe
	}
	var pins []func()
	release := func() {
		for i := len(pins) - 1; i >= 0; i-- {
			pins[i]()
		}
		pins = nil
	}
	for i, dir := range dirs {
		done, err := pinDir(dir, user, i == 0)
		if err != nil {
			release()
			return nil, ErrUnsafe
		}
		pins = append(pins, done)
	}
	return release, nil
}

// VerifyData runs only after taking the exclusive lock. The lock itself
// is checked on its actual handle. A standby process never probes live files.
func VerifyData(l Layout, user, logName string) error {
	if l != In(l.Dir) || !filepath.IsAbs(l.Dir) || filepath.Base(logName) != logName || logName == "" || logName == "." || logName == ".." {
		return ErrUnsafe
	}
	logPath := filepath.Join(l.Logs, logName)
	for _, name := range []string{l.DB, l.DB + "-journal", l.DB + "-wal", l.DB + "-shm", l.Settings, l.Categories, l.Names, l.Corrections, l.Suggestions, l.Sites, l.Language,
		filepath.Join(l.State, "last-exit.json"), filepath.Join(l.State, "running.json"),
		filepath.Join(l.State, "pause.json"), filepath.Join(l.State, "pause-said.json"), logPath, logPath + ".1"} {
		if err := verifyExisting(name, user); err != nil {
			return ErrUnsafe
		}
	}
	return nil
}
