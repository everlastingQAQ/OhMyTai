// Package siteicons keeps the icons of sites as a browser gave them, one file
// each in a private directory. A picture is untrusted: it is decoded within
// bounds and written anew as a PNG. A file's name is made of hashes and does
// not say its site. The package knows nothing of what is recorded or of who
// may ask; that is for those who use it.
//
// Every method degrades silently on I/O, ACL or corruption errors: an icon is
// never worth a failure elsewhere.
package siteicons

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/settings"
)

const (
	// MaxRaw bounds a picture as it is handed in and MaxSide its width and
	// height.
	MaxRaw  = 8 << 10
	MaxSide = 64
	// maxFile bounds what is written: MaxSide squared pixels of four bytes,
	// and the frame of a PNG.
	maxFile = 20 << 10
	// MaxFiles bounds the directory; the longest unwritten go first.
	MaxFiles = 512
	// keepFor is how long an icon is not asked for again.
	keepFor = 30 * 24 * time.Hour
	// depth is how many of a site's names, itself and those it is under, a
	// file is found by.
	depth = 8
)

// Store is the directory l.SiteIcons of user.
type Store struct {
	layout   paths.Layout
	user     string
	now      func() time.Time
	maxFiles int

	// disk orders what writes or reads the files. mu guards files alone, so
	// that Wants, which is asked where time is being counted, never waits for
	// a write to reach the disk.
	disk sync.Mutex
	mu   sync.Mutex
	// files is when each was written; nil until the directory has been read.
	files map[string]time.Time
}

// New keeps nothing until the first Put; it touches no file.
func New(l paths.Layout, user string) *Store {
	return &Store{layout: l, user: user, now: time.Now, maxFiles: MaxFiles}
}

func digest(s string, n int) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:n])
}

// name is made of a short hash of each of host's last label, last two and so on
// up to depth, so that a site can be forgotten together with everything under
// it and nothing besides, and then a hash of the whole.
func name(host string) string {
	var under []byte
	for i, n := len(host), 0; i > 0 && n < depth; n++ {
		i = strings.LastIndexByte(host[:i], '.')
		under = append(under, digest(host[i+1:], 4)...)
	}
	return "s" + string(under) + "-" + digest(host, 16) + ".png"
}

// under reports that the file is of site or of one under it. Of a site of more
// than depth labels only the last depth are compared.
func under(file, site string) bool {
	n := min(strings.Count(site, ".")+1, depth)
	i := len(site)
	for range n {
		i = strings.LastIndexByte(site[:i], '.')
	}
	levels := file[1:strings.IndexByte(file, '-')]
	return len(levels) >= 8*n && levels[8*(n-1):8*n] == digest(site[i+1:], 4)
}

func ours(file string) bool {
	body, ok := strings.CutSuffix(file, ".png")
	if !ok || len(body) == 0 || body[0] != 's' {
		return false
	}
	levels, whole, ok := strings.Cut(body[1:], "-")
	return ok && len(whole) == 32 && len(levels) >= 8 && len(levels) <= 8*depth && len(levels)%8 == 0 &&
		strings.Trim(levels+whole, "0123456789abcdef") == ""
}

// leftover reports the temporary file of a write of one of these files that
// did not come to its end.
func leftover(file string) bool {
	rest, ok := strings.CutPrefix(file, ".")
	of, _, temp := strings.Cut(rest, ".tmp-")
	return ok && temp && ours(of)
}

// Wants reports that there is no icon of host, or only an old one. It reads
// no more than memory once the directory has been listed.
func (s *Store) Wants(host string) bool {
	at, ok := s.seen(name(host))
	return !ok || s.now().Sub(at) >= keepFor
}

// Put takes a picture of host and keeps it, written anew. It reports whether
// what Get says has changed.
func (s *Store) Put(host string, raw []byte) bool {
	clean, ok := redraw(raw)
	if !ok || host == "" {
		return false
	}
	s.disk.Lock()
	defer s.disk.Unlock()
	done, err := paths.HoldSiteIcons(s.layout, s.user)
	if err != nil {
		return false
	}
	defer done()
	file, dir := name(host), s.layout.SiteIcons
	s.seen(file) // the directory is listed before it is added to
	if old, _, err := paths.ReadPrivateFile(dir, file, s.user, maxFile); err == nil && bytes.Equal(old, clean) {
		at := s.now()
		if paths.TouchPrivateFile(dir, file, s.user, at) == nil {
			s.note(file, at)
		}
		return false
	}
	if paths.VerifyExistingFile(dir, file, s.user) != nil || settings.WriteAtomic(filepath.Join(dir, file), clean) != nil {
		return false
	}
	s.note(file, s.now())
	s.prune()
	return true
}

// Get is the icon of host, a PNG, or nil.
func (s *Store) Get(host string) []byte {
	file := name(host)
	if _, ok := s.seen(file); !ok {
		return nil
	}
	s.disk.Lock()
	defer s.disk.Unlock()
	done, exists, err := paths.HoldExistingSiteIcons(s.layout, s.user)
	if err != nil || !exists {
		return nil
	}
	defer done()
	raw, _, err := paths.ReadPrivateFile(s.layout.SiteIcons, file, s.user, maxFile)
	if err != nil || !whole(raw) {
		s.remove(file)
		return nil
	}
	return raw
}

// Forget removes the icons of these sites and of everything under them. It also
// clears away what writes cut short have left, so it is worth calling with no
// site at all.
func (s *Store) Forget(sites ...string) {
	s.disk.Lock()
	defer s.disk.Unlock()
	done, exists, err := paths.HoldExistingSiteIcons(s.layout, s.user)
	if err != nil || !exists {
		return
	}
	defer done()
	s.sweep() // under disk, so none of them is being written
	s.mu.Lock()
	s.files = nil // what is really there
	s.mu.Unlock()
	for _, file := range s.oldestFirst() {
		if slices.ContainsFunc(sites, func(site string) bool { return under(file, site) }) {
			s.remove(file)
		}
	}
}

// sweep removes leftovers. The caller holds disk and the directory.
func (s *Store) sweep() {
	entries, err := os.ReadDir(s.layout.SiteIcons)
	if err != nil {
		return
	}
	for _, e := range entries {
		if leftover(e.Name()) && e.Type().IsRegular() {
			_ = paths.RemovePrivateFile(s.layout.SiteIcons, e.Name(), s.user)
		}
	}
}

// remove takes a file away. The caller holds disk and the directory.
func (s *Store) remove(file string) {
	if paths.RemovePrivateFile(s.layout.SiteIcons, file, s.user) == nil {
		s.mu.Lock()
		delete(s.files, file)
		s.mu.Unlock()
	}
}

// prune keeps the directory within its bound. The caller holds disk and the
// directory.
func (s *Store) prune() {
	all := s.oldestFirst()
	for _, file := range all[:max(len(all)-s.maxFiles, 0)] {
		s.remove(file)
	}
}

// seen is when file was written, if it is there.
func (s *Store) seen(file string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list()
	at, ok := s.files[file]
	return at, ok
}

func (s *Store) note(file string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files != nil {
		s.files[file] = at
	}
}

func (s *Store) oldestFirst() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list()
	all := make([]string, 0, len(s.files))
	for file := range s.files {
		all = append(all, file)
	}
	slices.SortFunc(all, func(a, b string) int {
		return cmp.Or(s.files[a].Compare(s.files[b]), strings.Compare(a, b))
	})
	return all
}

// list reads the directory once. The caller holds mu.
func (s *Store) list() {
	if s.files != nil {
		return
	}
	entries, err := os.ReadDir(s.layout.SiteIcons)
	if err != nil && !os.IsNotExist(err) {
		return
	}
	s.files = map[string]time.Time{}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && ours(e.Name()) {
			s.files[e.Name()] = info.ModTime()
		}
	}
}

// bounded looks at no more than the header.
func bounded(raw []byte) bool {
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	return err == nil && cfg.Width >= 1 && cfg.Height >= 1 && cfg.Width <= MaxSide && cfg.Height <= MaxSide
}

// whole decodes all of a picture, after its header has been found within bounds.
func whole(raw []byte) bool {
	if !bounded(raw) {
		return false
	}
	_, err := png.Decode(bytes.NewReader(raw))
	return err == nil
}

// redraw decodes a picture within bounds and writes its pixels anew: nothing
// but pixels is kept of what came in.
func redraw(raw []byte) ([]byte, bool) {
	if len(raw) == 0 || len(raw) > MaxRaw || !bounded(raw) {
		return nil, false
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	var out bytes.Buffer
	if png.Encode(&out, img) != nil || out.Len() > maxFile {
		return nil, false
	}
	return out.Bytes(), true
}
