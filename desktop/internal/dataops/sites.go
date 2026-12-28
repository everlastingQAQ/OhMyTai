package dataops

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/swap"
	"ohmytai/desktop/internal/websites"
)

// stageLeftOut prepares sites.json for a restore: what the backup left out of
// the websites stays left out, along with what is left out now, and the switch
// stays as it is. restored is what the backup unpacked, which need not be
// there; live is the current file; staged is where the new one goes. A file of
// a later version is not touched.
func stageLeftOut(restored, live, staged string) (swap.Change, bool, error) {
	none := swap.Change{}
	b, err := os.ReadFile(restored)
	if errors.Is(err, fs.ErrNotExist) {
		return none, false, nil
	}
	if err != nil {
		return none, false, err
	}
	from, err := websites.Parse(b)
	if err != nil {
		return none, false, err
	}
	current := websites.New()
	held, err := websites.Read(live)
	if err != nil {
		return none, false, err
	}
	if held != nil {
		switch d, err := websites.Parse(held); {
		case err == nil:
			current = d
		case errors.Is(err, websites.ErrNewer):
			return none, false, nil
		}
	}
	merged, err := websites.Merge(current, from.Omit).Encode()
	if err != nil {
		return none, false, err
	}
	if err := settings.WriteAtomic(staged, merged); err != nil {
		return none, false, err
	}
	return swap.Change{Name: filepath.Base(live)}, true, nil
}
