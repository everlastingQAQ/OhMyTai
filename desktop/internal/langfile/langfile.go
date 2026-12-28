// Package langfile keeps the user's choice of language in the data directory
// and tells the language in force from it. It is apart from lang so that
// whoever only words something knows nothing of files.
package langfile

import (
	"encoding/json"
	"io"
	"os"
	"sync"

	"ohmytai/desktop/internal/durable"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/strictjson"
)

// language.json holds the choice and nothing else. It is a file of its own so
// that an earlier version, which has only Chinese, never reads it and leaves
// it where it is.
type file struct {
	Version  int         `json:"version"`
	Language lang.Choice `json:"language"`
}

const (
	version = 1
	limit   = 256
)

// Load is the choice kept at path. A file that is missing or cannot be used
// means following the system: the choice is easily made again.
func Load(path string) lang.Choice {
	f, err := os.Open(path)
	if err != nil {
		return lang.System
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	var d file
	if err != nil || len(b) > limit || strictjson.Decode(b, &d) != nil || d.Version != version || !d.Language.Valid() {
		return lang.System
	}
	return d.Language
}

// At is the language in force for one who reads the choice once: the window
// process before it says something, and the program before there is a
// background.
func At(path, system string) lang.Lang { return lang.Resolve(Load(path), system) }

// Source is the choice as the background keeps it. system is the display
// language of Windows, which changes only with the next sign-in.
type Source struct {
	path, system string

	mu     sync.Mutex
	choice lang.Choice
}

// Open reads the choice kept at path.
func Open(path, system string) *Source {
	return &Source{path: path, system: system, choice: Load(path)}
}

// State is the choice and the language in force.
func (s *Source) State() lang.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return lang.State{Choice: s.choice, Language: lang.Resolve(s.choice, s.system)}
}

// Set keeps c. What cannot be kept does not take effect either: the next
// start, and the other processes, would not have it.
func (s *Source) Set(c lang.Choice) (lang.State, error) {
	if !c.Valid() {
		return s.State(), os.ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.Marshal(file{version, c})
	if err == nil {
		err = durable.WriteFile(s.path, append(b, '\n'))
	}
	if err == nil {
		s.choice = c
	}
	return lang.State{Choice: s.choice, Language: lang.Resolve(s.choice, s.system)}, err
}
