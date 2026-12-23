package ui

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/strictjson"
)

// Look is how the user wants the window: when it is light and when dark, and
// the colour of either. What the numbers mean is up to the page; Pane is the
// colour of the window before its page is there.
type Look struct {
	Mode  string `json:"mode"` // "sky" by the sun | "system" | "day" | "night"
	Day   Tint   `json:"day"`
	Night Tint   `json:"night"`
}

// Tint is the colour of the light or of the dark window.
type Tint struct {
	Hue  int    `json:"hue"`  // 0–359
	Rich int    `json:"rich"` // 0–150
	Pane string `json:"pane"` // #rrggbb
}

// look.json is a Look with the version of its layout.
type lookFile struct {
	Version int    `json:"version"`
	Mode    string `json:"mode"`
	Day     Tint   `json:"day"`
	Night   Tint   `json:"night"`
}

const (
	lookVersion = 1
	lookLimit   = 4 << 10
)

func (l Look) valid() bool {
	return slices.Contains([]string{"sky", "system", "day", "night"}, l.Mode) && l.Day.valid() && l.Night.valid()
}

func (t Tint) valid() bool {
	_, _, _, ok := rgb(t.Pane)
	return ok && t.Hue >= 0 && t.Hue < 360 && t.Rich >= 0 && t.Rich <= 150
}

// loadLook returns nil when nothing is chosen. A file that cannot be used
// means just that: the choice is easily made again.
func loadLook(path string) *Look {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, lookLimit+1))
	var d lookFile
	if err != nil || len(b) > lookLimit || strictjson.Decode(b, &d) != nil || d.Version != lookVersion {
		return nil
	}
	l := Look{d.Mode, d.Day, d.Night}
	if !l.valid() {
		return nil
	}
	return &l
}

func saveLook(path string, l Look) bool {
	if !l.valid() {
		return false
	}
	b, err := json.Marshal(lookFile{lookVersion, l.Mode, l.Day, l.Night})
	return err == nil && settings.WriteAtomic(path, append(b, '\n')) == nil
}

// address is where the window finds its page. The choice goes along so that
// the page is right at its first paint. l may be nil.
func (l *Look) address() string {
	if l == nil {
		return "/desktop.html"
	}
	return fmt.Sprintf("/desktop.html?look=%s.%d-%d.%d-%d", l.Mode, l.Day.Hue, l.Day.Rich, l.Night.Hue, l.Night.Rich)
}

// opensDark reports whether the window opens dark; system tells whether
// Windows is set to dark. l may be nil, which goes by the sun.
func (l *Look) opensDark(now time.Time, system func() bool) bool {
	if l != nil {
		switch l.Mode {
		case "system":
			return system()
		case "day":
			return false
		case "night":
			return true
		}
	}
	return night(now)
}

// pane is the colour of the window without its page: before the page is there
// and at the edges while resizing. l may be nil.
func (l *Look) pane(dark bool) (r, g, b uint8) {
	s := "#cde8f8"
	switch {
	case l != nil && dark:
		s = l.Night.Pane
	case l != nil:
		s = l.Day.Pane
	case dark:
		s = "#1b274e"
	}
	r, g, b, _ = rgb(s)
	return r, g, b
}
