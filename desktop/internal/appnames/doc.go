// Package appnames owns names.json: which recorded names are one and the same
// software, and the category of those that have no row in the settings. It
// holds the user's preferences about history only. Stored records are never
// rewritten, and nothing here has a say in what is recorded.
//
// A name is known by its key: what the database holds in an app column.
// Renaming an app does not change that, so what is kept here stays right.
package appnames

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/strictjson"
)

// FileName is the file's name in a data directory.
const FileName = "names.json"

// Version of the file. A higher one is another program's to read and write.
const Version = 1

// Bounds, far above what one person's history holds.
const (
	MaxNames  = 4096 // categories, and likewise names merged into others
	MaxMerges = 1024
	MaxDepth  = 8 // of merges of merged apps
	MaxBytes  = 1 << 20
)

var (
	ErrInvalid = errors.New("appnames: invalid")
	ErrNewer   = errors.New("appnames: from a newer version")
	ErrFull    = errors.New("appnames: too many names")
)

// Merge is several names that are one app. The head's key is the app's. Merges
// are flat: a key is in one of them at most, and a head is no member.
//
// Was is only for taking a merge apart: the merges of other apps that it took
// in, as they were, which Split gives back. Nothing else reads it.
type Merge struct {
	Head string `json:"head"`
	// Category is the app's when the head has no row in the settings, which
	// is where the category of one that has a row is.
	Category string   `json:"category,omitempty"`
	Names    []string `json:"names"`
	Was      []Merge  `json:"was,omitempty"`
}

// Doc is the content of names.json. Its bytes follow from its content, so that
// going back to an earlier state gives the earlier file.
type Doc struct {
	Version int `json:"version"`
	// Names are the categories of names without a row, by key. A reference to
	// a category that is gone reads as none, and counts again if it returns.
	Names  map[string]string `json:"names"`
	Merges []Merge           `json:"merges"`
}

// New has nothing in it.
func New() Doc { return Doc{Version: Version, Names: map[string]string{}, Merges: []Merge{}} }

// Empty: there is nothing a file would have to say.
func (d Doc) Empty() bool { return len(d.Names) == 0 && len(d.Merges) == 0 }

// Clone is a deep copy.
func (d Doc) Clone() Doc {
	c := New()
	c.Version = d.Version
	maps.Copy(c.Names, d.Names)
	c.Merges = append(c.Merges, cloneMerges(d.Merges)...)
	return c
}

func cloneMerges(merges []Merge) []Merge {
	out := slices.Clone(merges)
	for i := range out {
		out[i].Names = slices.Clone(out[i].Names)
		out[i].Was = cloneMerges(out[i].Was)
	}
	return out
}

// sort puts the merges and their names in the one order there is.
func (d *Doc) sort() { sortMerges(d.Merges) }

func sortMerges(merges []Merge) {
	for i := range merges {
		slices.Sort(merges[i].Names)
		sortMerges(merges[i].Was)
	}
	slices.SortFunc(merges, func(a, b Merge) int { return cmp.Compare(a.Head, b.Head) })
}

func (d Doc) valid() bool {
	if d.Version != Version || len(d.Names) > MaxNames || len(d.Merges) > MaxMerges {
		return false
	}
	for key, category := range d.Names {
		if !settings.ValidName(key) || !validCategory(category) {
			return false
		}
	}
	// Those that are kept to be given back count against the same bounds.
	merges, members := 0, 0
	// apart: no key is in two of them, and each, with what it took in itself, is
	// of the keys of inside; nil at the top, where any name may be.
	var apart func(some []Merge, inside map[string]bool, head string, depth int) bool
	apart = func(some []Merge, inside map[string]bool, head string, depth int) bool {
		if len(some) > 0 && depth > MaxDepth {
			return false
		}
		seen := map[string]bool{}
		for _, m := range some {
			if merges++; len(m.Names) == 0 || m.Category != "" && !validCategory(m.Category) || m.Head == head {
				return false
			}
			members += len(m.Names)
			own := map[string]bool{}
			for _, key := range append([]string{m.Head}, m.Names...) {
				if !settings.ValidName(key) || seen[key] || inside != nil && !inside[key] {
					return false
				}
				seen[key], own[key] = true, true
			}
			if merges > MaxMerges || members > MaxNames || !apart(m.Was, own, m.Head, depth+1) {
				return false
			}
		}
		return true
	}
	return apart(d.Merges, nil, "", 1)
}

func validCategory(id string) bool {
	return id == settings.Uncategorized || settings.ValidCategoryID(id)
}

// Encode is the file's content.
func (d Doc) Encode() ([]byte, error) {
	c := d.Clone()
	c.sort()
	if !c.valid() {
		return nil, ErrInvalid
	}
	b, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		return nil, err
	}
	if len(b)+1 > MaxBytes {
		return nil, ErrFull
	}
	return append(b, '\n'), nil
}

// Parse reads the file's content.
func Parse(b []byte) (Doc, error) {
	// The version first: a later one may have other fields.
	var head struct {
		Version int `json:"version"`
	}
	if len(b) > MaxBytes || json.Unmarshal(b, &head) != nil {
		return Doc{}, ErrInvalid
	}
	if head.Version > Version {
		return Doc{}, ErrNewer
	}
	var d Doc
	if strictjson.Decode(b, &d) != nil || !d.valid() {
		return Doc{}, ErrInvalid
	}
	d = d.Clone()
	d.sort()
	return d, nil
}
