// Package appid reduces volatile platform evidence to a local, path-free key.
// It is shared by the settings picker and the foreground sampler.
package appid

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Identity struct {
	ID  string `json:"id"`
	Exe string `json:"exe"`
}

// The discriminators are part of the on-disk format. A package application
// ID includes the specific app, not merely its package family. Conventional
// EXEs are distinguished by version-resource fields, never by installation
// paths, process IDs, window titles or the version number.
func digest(kind string, parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return kind + hex.EncodeToString(h[:16])
}

func Canonical(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func Package(id, exe string) Identity {
	if id == "" || len(id) > 512 || strings.ContainsAny(id, "/\\:\x00") || !utf8.ValidString(id) || strings.IndexFunc(id, unicode.IsControl) >= 0 {
		return Identity{}
	}
	return Identity{ID: digest("p", id), Exe: exe}
}

// Descriptive fields are publisher-supplied hints, not a signature. Use the
// executable as part of the key so a suite and its launcher stay separate.
func Classic(exe, company, product string) Identity {
	company, product = Canonical(company), Canonical(product)
	key := Canonical(exe)
	if company != "" || product != "" {
		kind := "v"
		if company == "" {
			kind = "d"
		} else if product == "" {
			kind = "c"
		}
		return Identity{ID: digest(kind, key, company, product), Exe: exe}
	}
	return Identity{ID: digest("x", key), Exe: exe}
}

func (a Identity) Valid() bool {
	if len(a.ID) != 33 || !strings.ContainsRune("pvxcd", rune(a.ID[0])) ||
		strings.Trim(a.ID[1:], "0123456789abcdef") != "" {
		return false
	}
	if a.ID[0] == 'x' && a.ID != Classic(a.Exe, "", "").ID {
		return false
	}
	return (a.Exe == "" && a.ID[0] == 'p') || ValidExe(a.Exe)
}

func ValidExe(exe string) bool {
	return len(exe) >= 5 && len(exe) <= 255 && strings.HasSuffix(strings.ToLower(exe), ".exe") &&
		!strings.ContainsAny(exe, `/\:*?"<>|`) && !strings.ContainsRune(exe, utf8.RuneError) &&
		exe == strings.TrimSpace(exe) && utf8.ValidString(exe) && strings.IndexFunc(exe, unicode.IsControl) < 0
}

func SharedHost(exe string) bool {
	switch Canonical(exe) {
	case "applicationframehost.exe", "runtimebroker.exe", "dllhost.exe", "rundll32.exe", "svchost.exe", "wwahost.exe", "java.exe", "javaw.exe", "dotnet.exe", "mshta.exe":
		return true
	}
	return false
}

// SystemShell reports whether exe is a transient Windows shell overlay
// (search, start menu, shell flyout, open-with, picker, lock screen) that
// automatic discovery skips unless explicitly configured by the user.
func SystemShell(exe string) bool {
	base := exe
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	switch Canonical(base) {
	case "searchhost.exe", "shellexperiencehost.exe", "shellhost.exe",
		"startmenuexperiencehost.exe", "openwith.exe", "pickerhost.exe", "lockapp.exe":
		return true
	}
	return false
}
