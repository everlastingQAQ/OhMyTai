package settings

import (
	"slices"

	"ohmytai/desktop/internal/strictjson"
)

// Check reads the two files' contents the way Load does, without a file system
// and without repairing anything: what does not validate is ErrInvalid.
// categories may be nil for the built-in ones.
func Check(settings, categories []byte) (Settings, error) {
	var d disk
	if strictjson.Decode(settings, &d) != nil {
		return Settings{}, ErrInvalid
	}
	s := d.settings()
	if !s.validDiskSettings() {
		return Settings{}, ErrInvalid
	}
	f := categoryFile{Version: categoryVersion, List: builtin}
	if categories != nil {
		f = categoryFile{}
		if strictjson.Decode(categories, &f) != nil || !f.valid() {
			return Settings{}, ErrInvalid
		}
	}
	f.apply(&s)
	s.Categories = slices.Clone(s.Categories)
	return s, s.Validate()
}
