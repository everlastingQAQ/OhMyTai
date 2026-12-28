package supervisor

import (
	"slices"

	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/settings"
)

// The language in force travels in the status to whoever words something: the
// tray, the notices and the page. Here it words the end of a pause and the
// names made up for apps without one. It changes nothing that is kept and
// nothing about recording.

// SetLanguage takes another language into force, at once.
func (s *Supervisor) SetLanguage(v lang.State) {
	s.words.Store(uint32(v.Language))
	s.update(func(st *Status) {
		st.Language, st.LanguageChoice = v.Language, v.Choice
		if st.Resumes != "" {
			st.Resumes = s.resumesLocked()
		}
	})
}

func (s *Supervisor) language() lang.Lang { return lang.Lang(s.words.Load()) }

// inStoredWords is a category edit with the names an English page shows put
// back to what is kept; false for a name that English does not allow.
func (c CategoryEdit) inStoredWords(set settings.Settings, l lang.Lang) (CategoryEdit, bool) {
	// Only what has been typed is put back: a restore names what was kept, and
	// so does an edit that leaves the name as it is.
	if c.Action != "add" && c.Action != "edit" ||
		slices.ContainsFunc(set.Categories, func(x settings.Category) bool { return x.ID == c.ID && x.Name == c.Name }) {
		return c, true
	}
	name, ok := set.StoredName(c.ID, c.Name, l)
	c.Name = name
	return c, ok
}
