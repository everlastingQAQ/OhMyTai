// Package backup owns the backup file: what is in it, how it is written and
// how it is checked before anything is believed. It knows the database and
// settings formats only through their own validators.
//
// A backup is a zip archive with exactly these entries: ohmytai.db,
// settings.json, optionally categories.json and look.json, and manifest.json,
// which names the format, its version, the database schema, the time range and
// the size and SHA-256 of every other entry.
//
// The content of names.json travels in the manifest, which is then of version
// 2. A build from before names.json reads no further than the version and says
// that the backup is from a newer one; it rejects any entry it does not know as
// not a backup at all, which would tell the user nothing. Without merged names
// a backup stays version 1, which such a build restores.
//
// The sites left out of the websites (sites.json) travel in the manifest the
// same way, which is then of version 3, and only when there are any. Whether
// websites are recorded does not travel: a restore does not turn that on. The
// sites themselves are in the database.
//
// The corrections made by hand (corrections.json) travel in the manifest too,
// which is then of version 4, and only when there are any: an older build
// restores a backup without them, and says of one with them that it is newer.
// One so large that it is past that build's bound on the manifest (some ten
// thousand corrections) it calls damaged instead.
package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/correction"
	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/correctionfile"
	"ohmytai/desktop/internal/outfile"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/strictjson"
	"ohmytai/desktop/internal/websites"
)

// The entry names, which are also the file names in a data directory.
const (
	Database    = "ohmytai.db"
	Settings    = "settings.json"
	Categories  = "categories.json"
	Look        = "look.json"
	Names       = appnames.FileName       // unpacked from the manifest
	Corrections = correctionfile.FileName // likewise
	Sites       = websites.FileName       // likewise: only the sites left out
	manifest    = "manifest.json"
)

const (
	Format    = "OhMyTai-backup"
	Version   = 1
	versioned = 2 // with names in the manifest
	leavesOut = 3 // with sites left out in the manifest
	corrected = 4 // with corrections in the manifest
	Schema    = 1
	Extension = ".otbak"
)

// Limits. A year of use is some tens of megabytes of database.
const (
	maxArchive  = 1 << 30
	maxDatabase = 2 << 30
	maxJSON     = 4 << 20
	maxLook     = 4 << 10
	maxManifest = 64<<10 + appnames.MaxBytes + websites.MaxBytes + correctionfile.MaxBytes
)

var (
	ErrForeign  = errors.New("backup: not a backup of this program")
	ErrDamaged  = errors.New("backup: damaged")
	ErrNewer    = errors.New("backup: from a newer version")
	ErrTooLarge = errors.New("backup: too large")
)

// Entry is one file in the archive.
type Entry struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest describes a backup. First and Last are Unix seconds bounding the
// recorded time, both zero when there is none.
type Manifest struct {
	Format  string  `json:"format"`
	Version int     `json:"version"`
	Schema  int     `json:"schema"`
	Created string  `json:"created"`
	Rows    int64   `json:"rows"`
	First   int64   `json:"first"`
	Last    int64   `json:"last"`
	Files   []Entry `json:"files"`
	// Names is names.json, in a manifest of version 2 or later.
	Names *appnames.Doc `json:"names,omitempty"`
	// LeftOut is the sites left out, in a manifest of version 3 or later.
	LeftOut []string `json:"leftOut,omitempty"`
	// Corrections are those of corrections.json, in a manifest of version 4.
	Corrections []correction.Correction `json:"corrections,omitempty"`
}

// Files are the sources of a backup. Database is a copy nothing writes to.
// Categories, Names, Corrections, Look and Sites may be empty or missing.
type Files struct{ Database, Settings, Categories, Names, Corrections, Look, Sites string }

func limit(name string) int64 {
	switch name {
	case Database:
		return maxDatabase
	case Settings, Categories:
		return maxJSON
	case Look:
		return maxLook
	}
	return 0
}

// Write makes a backup of src at target. It first verifies the sources, so
// that it never writes what Extract would refuse.
func Write(ctx context.Context, target string, src Files, created time.Time) (Manifest, error) {
	m := Manifest{Format: Format, Version: Version, Schema: Schema, Created: created.UTC().Format(time.RFC3339)}
	sum, err := activity.Inspect(ctx, src.Database)
	if err != nil {
		return m, contentError(err)
	}
	m.Rows = sum.Rows
	if !sum.Last.IsZero() {
		m.First, m.Last = sum.First.Unix(), sum.Last.Unix()
	}
	main, categories, _, err := checkedSettings(src.Settings, src.Categories)
	if err != nil {
		return m, err
	}
	names, err := readNames(src.Names)
	if err != nil {
		return m, err
	}
	if names != nil {
		m.Version, m.Names = versioned, names
	}
	omit, err := readLeftOut(src.Sites)
	if err != nil {
		return m, err
	}
	if omit != nil {
		m.Version, m.LeftOut = leavesOut, omit
	}
	corrections, err := readCorrections(src.Corrections)
	if err != nil {
		return m, err
	}
	if corrections != nil {
		m.Version, m.Corrections = corrected, corrections
	}
	// A look that cannot be used is a choice not made: leave it out.
	look, err := optional(src.Look, maxLook)
	if errors.Is(err, ErrTooLarge) || look != nil && !lookable(look) {
		look, err = nil, nil
	}
	if err != nil {
		return m, err
	}

	out, err := outfile.Create(target)
	if err != nil {
		return m, err
	}
	defer out.Discard()
	z := zip.NewWriter(out)
	add := func(name string, r io.Reader) error {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: created.UTC()})
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(w, h), cancellable{ctx, io.LimitReader(r, limit(name)+1)})
		if err != nil {
			return err
		}
		if n > limit(name) {
			return ErrTooLarge
		}
		m.Files = append(m.Files, Entry{name, n, hex.EncodeToString(h.Sum(nil))})
		return nil
	}
	db, err := os.Open(src.Database)
	if err != nil {
		return m, err
	}
	defer db.Close()
	if err := add(Database, db); err != nil {
		return m, err
	}
	for _, e := range []struct {
		name string
		body []byte
	}{{Settings, main}, {Categories, categories}, {Look, look}} {
		if e.body == nil {
			continue
		}
		if err := add(e.name, bytes.NewReader(e.body)); err != nil {
			return m, err
		}
	}
	w, err := z.CreateHeader(&zip.FileHeader{Name: manifest, Method: zip.Deflate, Modified: created.UTC()})
	if err != nil {
		return m, err
	}
	if err := json.NewEncoder(w).Encode(m); err != nil {
		return m, err
	}
	if err := z.Close(); err != nil {
		return m, err
	}
	info, err := out.Stat()
	if err != nil {
		return m, err
	}
	if info.Size() > maxArchive {
		return m, ErrTooLarge
	}
	if err := ctx.Err(); err != nil {
		return m, err
	}
	return m, out.Commit()
}

// Extract checks the backup at path and unpacks it into dir, which must be
// empty and private. Nothing in dir is to be used unless it returns nil.
func Extract(ctx context.Context, path, dir string) (Manifest, error) {
	var m Manifest
	info, err := os.Stat(path)
	if err != nil {
		return m, err
	}
	if !info.Mode().IsRegular() {
		return m, ErrForeign
	}
	if info.Size() > maxArchive {
		return m, ErrTooLarge
	}
	f, err := os.Open(path)
	if err != nil {
		return m, err
	}
	defer f.Close()
	if err := shaped(f, info.Size()); err != nil {
		return m, err
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return m, ErrDamaged
	}
	entries := map[string]*zip.File{}
	for _, e := range z.File {
		if (e.Name != manifest && limit(e.Name) == 0) || entries[e.Name] != nil || !e.Mode().IsRegular() ||
			e.Method != zip.Deflate && e.Method != zip.Store {
			return m, ErrForeign
		}
		entries[e.Name] = e
	}
	if entries[manifest] == nil || entries[Database] == nil || entries[Settings] == nil {
		return m, ErrDamaged
	}
	if m, err = readManifest(entries[manifest]); err != nil {
		return m, err
	}
	if len(m.Files) != len(entries)-1 {
		return m, ErrDamaged
	}
	if m.Names != nil {
		b, err := m.Names.Encode()
		if err != nil {
			return m, ErrDamaged
		}
		if err := os.WriteFile(filepath.Join(dir, Names), b, 0o600); err != nil {
			return m, err
		}
	}
	if m.Corrections != nil {
		b, err := correctionfile.Encode(m.Corrections)
		if err != nil {
			return m, ErrDamaged
		}
		if err := os.WriteFile(filepath.Join(dir, Corrections), b, 0o600); err != nil {
			return m, err
		}
	}
	if m.LeftOut != nil {
		d := websites.New()
		d.Omit = websites.WithoutLocal(m.LeftOut)
		b, err := d.Encode()
		if err != nil {
			return m, ErrDamaged
		}
		if err := os.WriteFile(filepath.Join(dir, Sites), b, 0o600); err != nil {
			return m, err
		}
	}
	seen := map[string]bool{}
	for _, want := range m.Files {
		e := entries[want.Name]
		if e == nil || seen[want.Name] || limit(want.Name) == 0 {
			return m, ErrDamaged
		}
		seen[want.Name] = true
		if want.Size < 0 || want.Size > limit(want.Name) || e.UncompressedSize64 > uint64(limit(want.Name)) {
			return m, ErrTooLarge
		}
		if err := unpack(ctx, e, filepath.Join(dir, want.Name), want); err != nil {
			return m, err
		}
	}
	return m, content(ctx, dir, m)
}

// shaped looks at the two ends of the file before any of it is parsed: ours
// starts with the database entry and ends in a small directory, so a hostile
// file cannot make the reader hold a great list in memory.
func shaped(f *os.File, size int64) error {
	var head [30 + len(Database)]byte
	if _, err := f.ReadAt(head[:], 0); err != nil || string(head[:4]) != "PK\x03\x04" || string(head[30:]) != Database {
		return ErrForeign
	}
	var end [22]byte
	if size < int64(len(head)+len(end)) {
		return ErrDamaged
	}
	if _, err := f.ReadAt(end[:], size-int64(len(end))); err != nil {
		return err
	}
	le := binary.LittleEndian
	count, length, offset := le.Uint16(end[10:]), int64(le.Uint32(end[12:])), int64(le.Uint32(end[16:]))
	if string(end[:4]) != "PK\x05\x06" || le.Uint16(end[20:]) != 0 || offset+length != size-int64(len(end)) {
		return ErrDamaged
	}
	if count > 5 || length > 4<<10 {
		return ErrForeign
	}
	return nil
}

func readManifest(e *zip.File) (Manifest, error) {
	var m Manifest
	r, err := e.Open()
	if err != nil {
		return m, ErrDamaged
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, maxManifest+1))
	if err != nil || len(b) > maxManifest {
		return m, ErrDamaged
	}
	// The format and version first: a later one may have other fields.
	var head struct {
		Format  string `json:"format"`
		Version int    `json:"version"`
		Schema  int    `json:"schema"`
	}
	if json.Unmarshal(b, &head) != nil {
		return m, ErrDamaged
	}
	switch {
	case head.Format != Format:
		return m, ErrForeign
	case head.Version > corrected || head.Schema > Schema:
		return m, ErrNewer
	case head.Version < Version || head.Schema != Schema:
		return m, ErrDamaged
	}
	if strictjson.Decode(b, &m) != nil || !m.consistent() {
		return m, ErrDamaged
	}
	return m, nil
}

// consistent: the version says which of the files that travel in it are there.
func (m Manifest) consistent() bool {
	switch m.Version {
	case Version:
		return m.Names == nil && m.LeftOut == nil && m.Corrections == nil
	case versioned:
		return m.Names != nil && m.LeftOut == nil && m.Corrections == nil
	case leavesOut:
		return len(m.LeftOut) > 0 && m.Corrections == nil
	}
	return len(m.Corrections) > 0 && (m.LeftOut == nil || len(m.LeftOut) > 0)
}

func unpack(ctx context.Context, e *zip.File, to string, want Entry) error {
	r, err := e.Open()
	if err != nil {
		return ErrDamaged
	}
	defer r.Close()
	f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	h, buf, total := sha256.New(), make([]byte, 64<<10), int64(0)
	for {
		if err := ctx.Err(); err != nil {
			f.Close()
			return err
		}
		n, rerr := r.Read(buf)
		if total += int64(n); total > want.Size {
			f.Close()
			return ErrDamaged
		}
		h.Write(buf[:n])
		// Kept apart from reading: a full disk is not a damaged backup.
		if _, err := f.Write(buf[:n]); err != nil {
			f.Close()
			return err
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return ErrDamaged
		}
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if total != want.Size || hex.EncodeToString(h.Sum(nil)) != want.SHA256 {
		return ErrDamaged
	}
	return nil
}

// content validates what was unpacked.
func content(ctx context.Context, dir string, m Manifest) error {
	sum, err := activity.Inspect(ctx, filepath.Join(dir, Database))
	if err != nil {
		return contentError(err)
	}
	if sum.Rows != m.Rows {
		return ErrDamaged
	}
	if _, _, _, err := checkedSettings(filepath.Join(dir, Settings), filepath.Join(dir, Categories)); err != nil {
		return err
	}
	look, err := optional(filepath.Join(dir, Look), maxLook)
	if err != nil {
		return err
	}
	if look != nil && !lookable(look) {
		return ErrDamaged
	}
	return nil
}

func contentError(err error) error {
	switch {
	case errors.Is(err, activity.ErrNewer):
		return ErrNewer
	case errors.Is(err, activity.ErrIncompatible), errors.Is(err, activity.ErrRecoveryNeeded):
		return ErrDamaged
	}
	return err
}

// readNames is the names to go into a backup: nil when there are none, or none
// that this program can read, which then stay where they are.
func readNames(path string) (*appnames.Doc, error) {
	if path == "" {
		return nil, nil
	}
	b, err := appnames.Read(path)
	if err != nil || b == nil {
		return nil, err
	}
	d, err := appnames.Parse(b)
	if err != nil || d.Empty() {
		return nil, nil
	}
	return &d, nil
}

// readCorrections is the corrections to go into a backup: nil when there are
// none, or none that this program can read, which then stay where they are.
func readCorrections(path string) (correction.List, error) {
	if path == "" {
		return nil, nil
	}
	b, err := correctionfile.Read(path)
	if err != nil || b == nil {
		return nil, err
	}
	l, err := correctionfile.Parse(b)
	if err != nil || len(l) == 0 {
		return nil, nil
	}
	return l, nil
}

// readLeftOut is the sites left out to go into a backup: nil when there are
// none, or the file is not one this program can read, which then stays where it
// is.
func readLeftOut(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	b, err := websites.Read(path)
	if err != nil || b == nil {
		return nil, err
	}
	d, err := websites.Parse(b)
	if err != nil || len(d.Omit) == 0 {
		return nil, nil
	}
	return d.Omit, nil
}

// lookable is as much of look.json as matters here: the window ignores one it
// cannot use.
func lookable(b []byte) bool {
	var v struct {
		Version int `json:"version"`
	}
	return json.Unmarshal(b, &v) == nil && v.Version == 1
}

// ReadSettings reads a settings file and its categories file, which need not
// be there, as strictly as a backup holds them. ErrDamaged: they are not
// readable settings.
func ReadSettings(main, categories string) (settings.Settings, error) {
	_, _, set, err := checkedSettings(main, categories)
	return set, err
}

func checkedSettings(main, categories string) (a, b []byte, set settings.Settings, err error) {
	if a, err = readSmall(main, maxJSON); err != nil {
		return
	}
	if b, err = optional(categories, maxJSON); err != nil {
		return
	}
	if set, err = settings.Check(a, b); err != nil {
		err = ErrDamaged
	}
	return
}

// Unreadable reports whether the database at path, which no Store has open,
// fails verification (ask only once recovery has had its turn: a journal still
// there then is one it could make nothing of): damaged, of an earlier or another format, or with a
// journal beside it. A file that is not there does not. Being held or refused
// by the system is an error, not damage, and ErrNewer says that a later
// version wrote it.
func Unreadable(ctx context.Context, path string) (bool, error) {
	// All of it can be read first: what follows is then about what it says.
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = io.Copy(io.Discard, cancellable{ctx, f})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return false, err
	}
	if activity.Newer(path) {
		return false, ErrNewer
	}
	switch _, err := activity.Inspect(ctx, path); {
	case err == nil:
		return false, nil
	case errors.Is(err, activity.ErrIncompatible), errors.Is(err, activity.ErrRecoveryNeeded):
		return true, nil
	default:
		return false, err
	}
}

func readSmall(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, ErrTooLarge
	}
	return b, nil
}

// optional is readSmall for a file that need not be there.
func optional(path string, max int64) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	b, err := readSmall(path, max)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

type cancellable struct {
	ctx context.Context
	r   io.Reader
}

func (c cancellable) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
