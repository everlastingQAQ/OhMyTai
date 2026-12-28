// Package websites is the feature that splits a browser's time by website:
// its settings file, the switch, and putting the extension, the helper and the
// link in place or taking them away. It knows the link and the setup only by
// the little it asks of them.
package websites

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"ohmytai/desktop/internal/browserwire"
)

// FileName is beside settings.json. It is a file of its own: the sites field
// of the settings stays off, since earlier versions call a file with it on
// damaged and start afresh.
const FileName = "sites.json"

const (
	docVersion = 1
	// MaxOmit bounds the sites left out by adding them one at a time. A
	// restore keeps every site that either list had, so the file can hold
	// more.
	MaxOmit = 200
	// MaxBytes bounds the file, and with it the list.
	MaxBytes = 256 << 10
)

var (
	ErrNewer   = errors.New("websites: written by a later version")
	ErrDamaged = errors.New("websites: unreadable")
)

// Doc is the file. Enabled is the switch. Omit lists sites whose time counts
// for the browser without a name, each with everything under it.
type Doc struct {
	Version int      `json:"version"`
	Enabled bool     `json:"enabled"`
	Omit    []string `json:"omit"`
}

// New is the file of one who has never touched the switch.
func New() Doc { return Doc{Version: docVersion, Omit: []string{}} }

// Parse accepts a file of this version that says nothing else.
func Parse(b []byte) (Doc, error) {
	if len(b) > MaxBytes {
		return Doc{}, ErrDamaged
	}
	var head struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(b, &head) != nil {
		return Doc{}, ErrDamaged
	}
	if head.Version > docVersion {
		return Doc{}, ErrNewer
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var out Doc
	if d.Decode(&out) != nil || out.Version != docVersion {
		return Doc{}, ErrDamaged
	}
	if _, err := d.Token(); err != io.EOF {
		return Doc{}, ErrDamaged
	}
	if out.Omit = WithoutLocal(out.Omit); !ValidOmit(out.Omit) {
		return Doc{}, ErrDamaged
	}
	if out.Omit == nil {
		out.Omit = []string{}
	}
	return out, nil
}

// Encode is the file's content.
func (d Doc) Encode() ([]byte, error) {
	d.Version = docVersion
	if d.Omit == nil {
		d.Omit = []string{}
	}
	if !ValidOmit(d.Omit) {
		return nil, ErrDamaged
	}
	b, err := json.MarshalIndent(d, "", "  ")
	// What could not be read back is not written.
	if err != nil || len(b) >= MaxBytes {
		return nil, ErrDamaged
	}
	return append(b, '\n'), nil
}

// WithoutLocal is a list as read, less the names of the local network: they are
// no sites, so there is nothing to leave out, and the rest of the list and the
// switch stand.
func WithoutLocal(list []string) []string {
	return slices.DeleteFunc(slices.Clone(list), browserwire.LocalName)
}

// ValidOmit reports whether list can be the sites left out.
func ValidOmit(list []string) bool {
	seen := make(map[string]bool, len(list))
	for _, host := range list {
		if !browserwire.Host(host) || seen[host] {
			return false
		}
		seen[host] = true
	}
	return true
}

// Reduce turns what a person typed into the name of a site: an address is cut
// down to its host, as the extension cuts it. "" when there is none.
func Reduce(typed string) string {
	s := strings.ToLower(strings.TrimSpace(typed))
	if _, rest, ok := strings.Cut(s, "://"); ok {
		s = rest
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.IndexByte(s, ':'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimPrefix(strings.TrimSuffix(s, "."), "www.")
	if !browserwire.Host(s) {
		return ""
	}
	return s
}

// Omitted reports whether host is one of list or under one.
func Omitted(list []string, host string) bool {
	return slices.ContainsFunc(list, func(o string) bool { return host == o || strings.HasSuffix(host, "."+o) })
}

// Merge is what is left out after restoring a backup that left out restored:
// what either left out, so that nothing left out now is recorded again.
func Merge(current Doc, restored []string) Doc {
	out := current
	out.Omit = slices.Clone(current.Omit)
	for _, host := range restored {
		if browserwire.Host(host) && !slices.Contains(out.Omit, host) {
			out.Omit = append(out.Omit, host)
		}
	}
	return out
}
