// Package launch decides the entry mode of the single exe (01-design §2.1):
// no arguments activates (or becomes the background and opens the window),
// --background starts without a window, --ui is the window process, with
// --panel the one started by a click at the tray icon. It
// imports neither the backend nor Wails; cmd/ohmytai wires the modes.
package launch

import "strings"

// Build is set with -ldflags "-X ohmytai/desktop/internal/launch.Build=...".
var Build = "dev"

// Settled holds "first" or "update" when started by settling from another folder.
var Settled string

// Exit codes of the entry paths that end before a mode runs.
const (
	ExitOK          = 0
	ExitRefused     = 1 // elevated token or session 0
	ExitUsage       = 2
	ExitActivateErr = 5
)

// Modes are the entry points. Only the selected one runs.
type Modes struct {
	// Precheck refuses an elevated token and session 0; false exits.
	Precheck func() bool
	// Settle moves a double-clicked build into home and ends an older one.
	// done is true when this process should exit with code without running Elect.
	Settle func() (done bool, code int)
	// CleanHome removes leftover .old / .new files next to home (best effort).
	CleanHome func()
	// Elect takes Local\OhMyTai-<SID>-bg; owned is false when another
	// background holds it. The mutex is kept until the process ends.
	Elect func() (owned bool, err error)
	// Background runs the background; fromUser opens the window once.
	Background func(fromUser bool) int
	// UI runs the Wails window process.
	UI func() int
	// Panel runs the window process for the tray panel.
	Panel func() int
	// IconHelper runs the short-lived icon extraction subprocess.
	IconHelper func() int
	// Activate asks the running background to show the window over -ctl.
	// again is true when no background answered and its mutex is gone:
	// the caller runs the election again.
	Activate func() (code int, again bool)
}

// Mode names returned by Parse.
const (
	ModeActivate   = "activate"
	ModeBackground = "background"
	ModeUI         = "ui"
	ModePanel      = "panel"
	ModeIconHelper = "icon-helper"
)

func parseSettled(args []string) (kind string, isSettled bool) {
	if len(args) != 1 {
		return "", false
	}
	switch strings.ToLower(args[0]) {
	case "--settled":
		return "", true
	case "--settled=first":
		return "first", true
	case "--settled=update":
		return "update", true
	}
	return "", false
}

// Parse maps arguments to a mode. Unknown arguments are an error.
func Parse(args []string) (string, bool) {
	switch {
	case len(args) == 0:
		return ModeActivate, true
	case len(args) == 1 && strings.EqualFold(args[0], "--background"):
		return ModeBackground, true
	case len(args) == 1 && strings.EqualFold(args[0], "--ui"):
		return ModeUI, true
	case len(args) == 2 && strings.EqualFold(args[0], "--ui") && strings.EqualFold(args[1], "--panel"):
		return ModePanel, true
	case len(args) == 1 && strings.EqualFold(args[0], "--icon-helper"):
		return ModeIconHelper, true
	}
	if _, ok := parseSettled(args); ok {
		return ModeActivate, true
	}
	return "", false
}

// Dispatch runs exactly one mode for args (without the program name).
func Dispatch(args []string, m Modes) int {
	Settled = ""
	mode, ok := Parse(args)
	if !ok {
		return ExitUsage
	}
	if m.Precheck != nil && !m.Precheck() {
		return ExitRefused
	}
	switch mode {
	case ModeUI:
		return m.UI()
	case ModePanel:
		if m.Panel == nil {
			return m.UI()
		}
		return m.Panel()
	case ModeIconHelper:
		if m.IconHelper == nil {
			return ExitUsage
		}
		return m.IconHelper()
	case ModeBackground:
		owned, err := m.Elect()
		if err != nil {
			return ExitActivateErr
		}
		if !owned {
			return ExitOK // a background already runs: exit quietly (§6.1 item 4)
		}
		return m.Background(false)
	}
	settled, isSettled := parseSettled(args)
	Settled = settled
	if !isSettled && Build != "dev" && m.Settle != nil {
		if done, code := m.Settle(); done {
			return code
		}
	}
	if isSettled && m.CleanHome != nil {
		m.CleanHome()
	}
	// activate: up to three elections, for a background that exits while
	// we are trying to reach it.
	for range 3 {
		owned, err := m.Elect()
		if err != nil {
			return ExitActivateErr
		}
		if owned {
			return m.Background(true)
		}
		code, again := m.Activate()
		if !again {
			return code
		}
	}
	return ExitActivateErr
}
