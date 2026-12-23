// Package settings owns settings.json (version 2) and categories.json beside
// it: their schemas, validation and atomic replacement. Only the background
// supervisor writes them. Nothing here
// holds paths of user executables, window titles or URLs; apps are basenames.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/strictjson"
)

const (
	Version              = 2
	ConsentTextVersion   = 3
	LegacyConsentVersion = 2
	Automatic            = "automatic"
	Selected             = "selected"
	Uncategorized        = "Uncategorized"
)

const maxRev = 1<<53 - 1 // JSON revisions must round-trip through the page.

// Policies mirror activity.Policy names.
var Policies = []string{"Standard", "Exclude"}

var (
	ErrInvalid = errors.New("settings: invalid")
	ErrNoApps  = errors.New("settings: no apps")
)

type Consent struct {
	Granted     bool   `json:"granted"`
	At          string `json:"at,omitempty"`
	TextVersion int    `json:"textVersion,omitempty"`
}

type Sites struct {
	Enabled bool `json:"enabled"`
}

type App struct {
	// Empty ID is reserved for existing EXE-basename rules. Record is the
	// old immutable storage key if a legacy display name was changed.
	ID       string `json:"id"`
	Record   string `json:"record,omitempty"`
	Exe      string `json:"exe"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Policy   string `json:"policy"`
	Source   string `json:"source"`
}

type Domain struct {
	Domain   string `json:"domain"`
	Category string `json:"category"`
	Policy   string `json:"policy"`
}

// Settings is the user's preferences. Rev increases on every successful save.
type Settings struct {
	Mode      string   `json:"mode"`
	Version   int      `json:"version"`
	Rev       uint64   `json:"rev"`
	Consent   Consent  `json:"consent"`
	Paused    bool     `json:"paused"`
	Autostart bool     `json:"autostart"`
	Sites     Sites    `json:"sites"`
	Apps      []App    `json:"apps"`
	Domains   []Domain `json:"domains"`
	// nil stands for the ones it begins with; empty means all were removed.
	Categories []Category `json:"categories"`
}

// disk is settings.json: exactly what the previous version of the program
// reads, which rejects anything more and then forgets every exclusion.
type disk struct {
	Mode      string   `json:"mode"`
	Version   int      `json:"version"`
	Rev       uint64   `json:"rev"`
	Consent   Consent  `json:"consent"`
	Paused    bool     `json:"paused"`
	Autostart bool     `json:"autostart"`
	Sites     Sites    `json:"sites"`
	Apps      []App    `json:"apps"`
	Domains   []Domain `json:"domains"`
}

func (d disk) settings() Settings {
	return Settings{Mode: d.Mode, Version: d.Version, Rev: d.Rev, Consent: d.Consent, Paused: d.Paused,
		Autostart: d.Autostart, Sites: d.Sites, Apps: d.Apps, Domains: d.Domains}
}

// Default is the privacy-first value: no consent, paused, empty catalog.
func Default() Settings {
	return Settings{Version: Version, Mode: Automatic, Paused: true, Apps: []App{}, Domains: []Domain{}, Categories: slices.Clone(builtin)}
}

// Clone returns a deep copy.
func (s Settings) Clone() Settings {
	c := s
	c.Apps = append([]App{}, s.Apps...)
	c.Domains = append([]Domain{}, s.Domains...)
	c.Categories = append([]Category{}, s.categories()...)
	return c
}

// Public is the settings.get payload: everything but consent.at.
func (s Settings) Public() Settings {
	c := s.Clone()
	c.Consent.At = ""
	for i := range c.Apps {
		c.Apps[i].Record = ""
	}
	return c
}

// Validate checks structure only. Display-name rules are checked again by
// activity.Open, the single source of truth, before a session starts.
func (s *Settings) Validate() error {
	if s.Version != Version || s.Rev > maxRev || (s.Mode != Automatic && s.Mode != Selected) {
		return fmt.Errorf("%w: version", ErrInvalid)
	}
	if s.Apps == nil {
		s.Apps = []App{}
	}
	if s.Domains == nil {
		s.Domains = []Domain{}
	}
	if s.Categories == nil {
		s.Categories = slices.Clone(builtin)
	}
	if !validCategories(s.Categories) {
		return fmt.Errorf("%w: categories", ErrInvalid)
	}
	ids, names, records := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i := range s.Apps {
		a := &s.Apps[i]
		if a.ID == "" {
			if ValidExe(a.Exe) != nil || a.Source == "catalog" || (a.Record != "" && !ValidName(a.Record)) {
				return fmt.Errorf("%w: legacy app", ErrInvalid)
			}
		} else if !(appid.Identity{ID: a.ID, Exe: a.Exe}).Valid() || a.Record != "" {
			return fmt.Errorf("%w: identity", ErrInvalid)
		}
		if !ValidName(a.Name) {
			return fmt.Errorf("%w: name", ErrInvalid)
		}
		if a.Category == "" {
			a.Category = s.Known(other)
		}
		if a.Policy == "" {
			a.Policy = "Standard"
		}
		if a.Source == "" {
			a.Source = "user"
		}
		if a.Category != Uncategorized && !s.has(a.Category) || !oneOf(a.Policy, Policies) || (a.Source != "user" && a.Source != "catalog") {
			return fmt.Errorf("%w: app fields", ErrInvalid)
		}
		e, n, key := a.Key(), strings.ToLower(a.Name), strings.ToLower(a.StorageKey())
		if ids[e] || names[n] || records[key] {
			return fmt.Errorf("%w: duplicate app", ErrInvalid)
		}
		ids[e], names[n], records[key] = true, true, true
	}
	for _, d := range s.Domains {
		if d.Domain == "" || d.Category != Uncategorized && !isBuiltin(d.Category) || !oneOf(d.Policy, Policies) {
			return fmt.Errorf("%w: domain", ErrInvalid)
		}
	}
	if s.Consent.Granted {
		if !validInstant(s.Consent.At) || s.Consent.TextVersion <= 0 {
			return fmt.Errorf("%w: consent", ErrInvalid)
		}
	} else if s.Consent.At != "" || s.Consent.TextVersion != 0 {
		return fmt.Errorf("%w: consent", ErrInvalid)
	}
	return nil
}

func validInstant(value string) bool {
	if _, err := time.Parse(time.RFC3339, value); err != nil {
		return false
	}
	// time.Parse also accepts a one-digit hour, a comma fraction and
	// offsets of +24:00 or +00:60, outside RFC 3339.
	if value[13] != ':' || strings.ContainsRune(value, ',') {
		return false
	}
	if strings.HasSuffix(value, "Z") {
		return true
	}
	offset := value[len(value)-5:]
	return offset[:2] < "24" && offset[3:] < "60"
}

// ValidExe accepts a basename ending in .exe, 5 to 255 bytes, no separators.
// Reject the replacement character too: encoding/json replaces an unpaired
// UTF-16 surrogate with it instead of rejecting the corrupted executable.
func ValidExe(exe string) error {
	if !appid.ValidExe(exe) {
		return fmt.Errorf("%w: exe", ErrInvalid)
	}
	return nil
}

// ValidName mirrors span.ValidName and NameBytes in the backend: after an
// optional .exe suffix, 1 to 96 bytes of letters, digits, inner spaces, _ + -.
// activity.Open checks it again before any session starts.
func ValidName(name string) bool {
	base := trimExe(name)
	if base == "" || len(base) > 96 || base != strings.TrimSpace(base) || !utf8.ValidString(base) {
		return false
	}
	for _, r := range base {
		if !isLetter(r) && !isDigit(r) && !strings.ContainsRune(" _+-", r) {
			return false
		}
	}
	return true
}

func isLetter(r rune) bool { return unicode.IsLetter(r) }
func isDigit(r rune) bool  { return unicode.IsDigit(r) }

func trimExe(s string) string {
	if len(s) >= 4 && strings.EqualFold(s[len(s)-4:], ".exe") {
		return s[:len(s)-4]
	}
	return s
}

func oneOf(v string, set []string) bool {
	for _, s := range set {
		if v == s {
			return true
		}
	}
	return false
}

// Store reads and atomically replaces the settings file and the categories
// file.
type Store struct {
	Path       string
	Categories string // empty: categories.json beside Path
	Now        func() time.Time
}

// LoadResult tells the supervisor what it found.
type LoadResult struct {
	Settings Settings
	// Reset is set when the file existed but could not be parsed; the
	// original was renamed to BadName and defaults are in effect.
	Reset       bool
	BadName     string
	Created     bool
	Invalidated bool // a stale grant or unpaused default must be saved back
	Migrated    bool // v1 scope is always the previous selected list
	// BadCategories is the new name of a damaged categories file. The five
	// built-in ones apply; the settings are unaffected.
	BadCategories string
}

// Load reads both files. A missing settings file yields defaults (Created).
// One that does not parse or validate is renamed to <name>.bad-<UTC> byte for
// byte and defaults are returned. An I/O error is returned as is.
func (st *Store) Load() (LoadResult, error) {
	// Both are read before either may be renamed, so that an I/O error
	// cannot lose the notice of a damaged settings file.
	b, err := os.ReadFile(st.Path)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return LoadResult{}, err
	}
	categories, badCategories, err := st.readCategories()
	if err != nil {
		return LoadResult{}, err
	}
	r := LoadResult{Settings: Default(), Created: true}
	if !missing {
		if r, err = st.decode(b); err != nil {
			return LoadResult{}, err
		}
	}
	categories.apply(&r.Settings)
	r.BadCategories = badCategories
	return r, nil
}

func (st *Store) decode(b []byte) (LoadResult, error) {
	var d disk
	ok := strictjson.Decode(b, &d) == nil
	s := d.settings()
	migrated := false
	valid := ok && s.validDiskSettings()
	if !valid {
		s, migrated = upgrade(b)
	}
	if valid || migrated {
		invalidated := false
		if !s.Authorized() {
			invalidated = s.Consent.Granted || !s.Paused
			s.Consent = Consent{}
			s.Paused = true
		}
		return LoadResult{Settings: s, Invalidated: invalidated, Migrated: migrated}, nil
	}
	bad, err := st.keepBad(st.Path)
	if err != nil {
		return LoadResult{}, err
	}
	return LoadResult{Settings: Default(), Reset: true, BadName: bad}, nil
}

// Missing API defaults must never silently repair a damaged disk record.
func (s *Settings) validDiskSettings() bool {
	if s.Rev == 0 || s.Sites.Enabled || len(s.Domains) > 0 {
		return false
	}
	for _, a := range s.Apps {
		if a.Category == "" || a.Policy == "" || a.Source == "" {
			return false
		}
	}
	return s.Validate() == nil
}

// Reserve the target before renaming. Two corrupt files in the same second
// must not replace one another, including on systems where Rename replaces.
func (st *Store) keepBad(file string) (string, error) {
	base := fmt.Sprintf("%s.bad-%s", file, st.now().UTC().Format("20060102T150405Z"))
	for n := 0; ; n++ {
		path := base
		if n > 0 {
			path = fmt.Sprintf("%s-%d", base, n)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if err = f.Close(); err == nil {
			err = os.Rename(file, path)
		}
		if err != nil {
			_ = os.Remove(path)
			return "", err
		}
		syncDir(filepath.Dir(path))
		return filepath.Base(path), nil
	}
}

// Save validates s, increments Rev and atomically replaces the files, the
// categories first. The returned value is what is now on disk; on error the
// caller keeps its copy.
func (st *Store) Save(s Settings) (Settings, error) {
	s = s.Clone()
	if err := s.Validate(); err != nil {
		return Settings{}, err
	}
	if s.Rev >= maxRev {
		return Settings{}, ErrInvalid
	}
	s.Rev++
	d, f := split(s)
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return Settings{}, err
	}
	undo, err := st.writeCategories(f)
	if err != nil {
		return Settings{}, err
	}
	if err := WriteAtomic(st.Path, append(b, '\n')); err != nil {
		undo()
		return Settings{}, err
	}
	return s, nil
}

func (st *Store) now() time.Time {
	if st.Now != nil {
		return st.Now()
	}
	return time.Now()
}

// WriteAtomic writes a sibling temp file, flushes it and replaces path.
func WriteAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp) // our own temp file only
		}
	}()
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := replaceFile(tmp, path); err != nil {
		return err
	}
	ok = true
	syncDir(dir)
	return nil
}
