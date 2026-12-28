// Package browsersetup puts on this computer what a browser needs to reach
// OhMyTai: the extension's folder, the helper and its description, and the
// registration under the current user. It knows the helper by its sidecar and
// the browsers by their documented places, and nothing of what is recorded.
package browsersetup

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ohmytai/desktop/internal/browserwire"
	"ohmytai/desktop/internal/settings"
)

//go:embed extension
var extension embed.FS

// The build puts the helper here before it compiles the program.
//
//go:embed all:payload
var payload embed.FS

// Helper is the helper that came with this program, nil if none did.
func Helper() []byte {
	b, err := payload.ReadFile("payload/browserhost.exe")
	if err != nil {
		return nil
	}
	return b
}

// Version is the extension's, as its manifest says.
func Version() string {
	var v struct {
		Version string `json:"version"`
	}
	b, err := extension.ReadFile("extension/manifest.json")
	if err != nil || json.Unmarshal(b, &v) != nil {
		return ""
	}
	return v.Version
}

// Registry is where each browser looks for a helper of our name. A value is
// the path of the helper's description.
type Registry interface {
	Read(browser string) (value string, exists bool, err error)
	Write(browser, value string) error
	Delete(browser string) error
}

const (
	manifestName = browserwire.HostName + ".json"
	helperStem   = "browserhost-"
)

// Setup writes into Dir, a folder of its own inside the data directory.
type Setup struct {
	Dir      string
	Browsers []string
	Registry Registry
	// Helper is the program; Suffix the end of its file name.
	Helper []byte
	Suffix string
	Where  browserwire.Where
}

var errNoHelper = errors.New("browsersetup: this build has no helper")

// Folder is the extension to be loaded into a browser.
func (s *Setup) Folder() string { return filepath.Join(s.Dir, "extension") }

func (s *Setup) manifest() string { return filepath.Join(s.Dir, manifestName) }

// helperName changes with the content: a helper that a browser is running
// cannot be written over.
func (s *Setup) helperName() string {
	sum := sha256.Sum256(s.Helper)
	return helperStem + hex.EncodeToString(sum[:6]) + s.Suffix
}

// IsHelper reports whether image is a helper of ours, of this version or an
// earlier one that a browser still runs. same compares two paths.
func (s *Setup) IsHelper(image string, same func(a, b string) bool) bool {
	name := filepath.Base(image)
	return strings.HasPrefix(strings.ToLower(name), helperStem) && same(image, filepath.Join(s.Dir, name))
}

// IsCurrent reports whether a helper of ours is this build's own.
func (s *Setup) IsCurrent(image string) bool {
	return strings.EqualFold(filepath.Base(image), s.helperName())
}

// Install writes what is missing or differs.
func (s *Setup) Install() error {
	if len(s.Helper) == 0 {
		return errNoHelper
	}
	if err := os.MkdirAll(s.Folder(), 0o700); err != nil {
		return err
	}
	names, err := fs.Glob(extension, "extension/*")
	if err != nil {
		return err
	}
	// The manifest last: a browser takes the other files in once it says so.
	slices.SortStableFunc(names, func(a, b string) int {
		return strings.Count(a, "/manifest.json") - strings.Count(b, "/manifest.json")
	})
	for _, name := range names {
		b, err := extension.ReadFile(name)
		if err != nil {
			return err
		}
		if err := keep(filepath.Join(s.Folder(), filepath.Base(name)), b); err != nil {
			return err
		}
	}
	helper := filepath.Join(s.Dir, s.helperName())
	if old, err := os.ReadFile(helper); err != nil || !bytes.Equal(old, s.Helper) {
		if err := settings.WriteAtomic(helper, s.Helper); err != nil {
			return err
		}
	}
	if err := os.Chmod(helper, 0o700); err != nil {
		return err
	}
	where, err := json.Marshal(s.Where)
	if err != nil {
		return err
	}
	if err := keep(filepath.Join(s.Dir, browserwire.Sidecar), where); err != nil {
		return err
	}
	description, err := json.MarshalIndent(map[string]any{
		"name": browserwire.HostName, "description": "OhMyTai", "path": helper, "type": "stdio",
		"allowed_origins": []string{browserwire.Origin},
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := keep(s.manifest(), description); err != nil {
		return err
	}
	s.sweep(filepath.Base(helper))
	return nil
}

func keep(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return settings.WriteAtomic(path, data)
}

// sweep removes earlier helpers. One that still runs stays for now.
func (s *Setup) sweep(current string) {
	old, _ := filepath.Glob(filepath.Join(s.Dir, helperStem+"*"))
	for _, path := range old {
		if filepath.Base(path) != current {
			_ = os.Remove(path)
		}
	}
}

// ours: an entry that points into our folder was written by us.
func (s *Setup) ours(value string) bool { return strings.EqualFold(value, s.manifest()) }

// Register adds the entry where there is none, and leaves another's alone.
func (s *Setup) Register() (taken []string, err error) {
	for _, browser := range s.Browsers {
		value, exists, readErr := s.Registry.Read(browser)
		switch {
		case readErr != nil:
			err = errors.Join(err, readErr)
		case exists && !s.ours(value):
			taken = append(taken, browser)
		case !exists || value != s.manifest():
			err = errors.Join(err, s.Registry.Write(browser, s.manifest()))
		}
	}
	return taken, err
}

// Unregister removes the entries that are ours. The files stay: a browser may
// still have the folder loaded.
func (s *Setup) Unregister() (err error) {
	for _, browser := range s.Browsers {
		value, exists, readErr := s.Registry.Read(browser)
		switch {
		case readErr != nil:
			err = errors.Join(err, readErr)
		case exists && s.ours(value):
			err = errors.Join(err, s.Registry.Delete(browser))
		}
	}
	return err
}
