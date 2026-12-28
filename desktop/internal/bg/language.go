package bg

import (
	"sync"

	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/langfile"
	"ohmytai/desktop/internal/supervisor"
)

// switcher takes the user's choice of language: it keeps it and has it in
// force at once. The status carries it on to the tray, to later notices and
// to the window; recording is not touched.
type switcher struct {
	mu    sync.Mutex // one choice after the other
	words *langfile.Source
	sup   *supervisor.Supervisor
}

func (s *switcher) Choose(c lang.Choice) (lang.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now, err := s.words.Set(c)
	if err == nil {
		s.sup.SetLanguage(now)
	}
	return now, err
}
