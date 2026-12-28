package supervisor

// Saving a change that names.json, settings.json or suggestions.json, or
// several of them, take part in.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"ohmytai/desktop/internal/appnames"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/swap"
)

// saveNames writes what the change comes to and returns the settings then in
// force. One file is replaced atomically by itself; more go through the swap,
// so that a stop at any moment leaves all of the old state or all of the new
// one. suggestions.json is beside the settings for that.
func (s *Supervisor) saveNames(change namesChange) (settings.Settings, error) {
	names := s.namesStore()
	switch {
	case change.sug != nil && change.settings == nil && !change.docMoves:
		return change.current, s.saveSuggestions(*change.sug)
	case change.sug != nil: // one more file than the others: the swap
	case change.settings == nil:
		if !change.docMoves {
			return change.current, nil
		}
		_, err := names.Save(change.doc)
		// The new file may be there although its place was not confirmed. Then
		// it is what holds, for this run as for the next.
		if err != nil && names.Holds(change.doc) {
			s.d.Logf("names_file unconfirmed")
			err = nil
		}
		return change.current, err
	case !change.docMoves:
		return s.save(*change.settings)
	}
	sw := swap.Swapper{Dir: filepath.Dir(s.d.Settings.Path), Fault: s.d.SwapFault}
	work, err := sw.Stage()
	if err != nil {
		return change.current, err
	}
	fail := func(err error) (settings.Settings, error) {
		if resume := sw.Resume(); resume != nil || errors.Is(err, swap.ErrUnfinished) {
			// What is on disk is not known to be whole: nothing goes on
			// before the files are read again.
			s.mu.Lock()
			s.retryFrom = "start"
			s.mu.Unlock()
			s.closeAsync("swap")
		}
		return change.current, errors.Join(err, errors.New("supervisor: names not saved"))
	}
	var changes []swap.Change
	saved := change.current
	if change.settings != nil {
		main := filepath.Base(s.d.Settings.Path)
		categories := filepath.Base(s.d.Settings.Categories)
		if s.d.Settings.Categories == "" {
			categories = "categories.json"
		}
		staged := &settings.Store{Path: filepath.Join(work, main), Categories: filepath.Join(work, categories)}
		if saved, err = staged.Save(*change.settings); err != nil {
			return fail(err)
		}
		_, err = os.Lstat(staged.Categories)
		changes = append(changes, swap.Change{Name: main}, swap.Change{Name: categories, Remove: errors.Is(err, fs.ErrNotExist)})
	}
	stage := func(name string, empty bool, encode func() ([]byte, error)) error {
		changes = append(changes, swap.Change{Name: name, Remove: empty})
		if empty {
			return nil
		}
		b, err := encode()
		if err != nil {
			return err
		}
		return settings.WriteAtomic(filepath.Join(work, name), b)
	}
	if change.docMoves {
		if err := stage(appnames.FileName, change.doc.Empty(), change.doc.Encode); err != nil {
			return fail(err)
		}
	}
	if change.sug != nil {
		if err := stage(filepath.Base(s.suggestStore().Path), change.sug.Empty(), change.sug.Encode); err != nil {
			return fail(err)
		}
	}
	if err := sw.Replace(changes); err != nil {
		return fail(err)
	}
	if change.sug != nil {
		s.mu.Lock()
		s.sug.doc = *change.sug
		s.mu.Unlock()
	}
	if change.settings == nil {
		return saved, nil
	}
	s.follow(saved)
	return saved, nil
}
