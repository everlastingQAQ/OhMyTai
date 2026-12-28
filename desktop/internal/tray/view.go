// Package tray is the background's Win32 tray icon and the native status
// window used when the tray or WebView2 is unavailable (01-design §6.6).
// It talks to the supervisor only through View values and Callbacks; it
// imports neither the supervisor nor Wails.
package tray

import (
	"strings"
	"time"

	"ohmytai/desktop/internal/lang"
)

// View is what the tray shows.
type View struct {
	Language                              lang.Lang // of everything said here
	Resumes                               string    // when a pause ends by itself, or ""
	Today                                 string    // today's time so far, or ""
	Phase                                 string
	Stop                                  string
	Code                                  string
	Paused                                bool
	Consent                               bool
	StatusRev                             uint64
	CaptureRev                            uint64
	UIDown, KeepStatus                    bool // do not launch a window on a missing pipe or lose the last exit path
	IPCFailed                             bool
	ReadStalled                           bool
	WriteBad                              bool // lost or unconfirmed seconds, or a write state to warn about
	SettingsBad                           bool // preference unsaved
	RecoveryNotice                        string
	WriteNear                             bool
	WriteState, WriteClass                string
	WriteFull, WriteDelayed, AutoMismatch bool
	Lost, Unconfirmed                     int
	UI                                    string // ui ownership: none, starting, ready, disconnected, adopting
	UIKillID                              uint64 // ticket for this process and disconnection
	UIStuck                               bool   // disconnected or adopting for more than 15 s
	WebView2OK, WebView2Failed            bool
}

// Callbacks run on goroutines started by the tray thread, except
// EndSession which the tray thread waits for (bounded by its budget).
type Callbacks struct {
	Show  func()
	Panel func(Click) // a single use of the icon
	// Pause lasts as long as choice says: "30m", "1h", "tomorrow", or "" until
	// it is ended.
	Pause        func(baseRev uint64, choice string)
	Hover        func()           // the pointer is on the icon: its text is about to be read
	Minute       func(inUse bool) // once a minute, with whether someone is at the computer
	Wake         func()           // the computer woke, or its clock was set
	Resume       func(baseRev uint64)
	Retry        func(statusRev uint64)
	Exit         func()
	KillUI       func(id uint64)
	OpenDownload func()
	ZoneCheck    func()
	Logf         func(string, ...any)
	TrayState    func(state string) // "ok", "retrying", "unavailable"
	// EndSession is WM_ENDSESSION(TRUE): start stopping and wait at most
	// the budget for the result.
	EndSession func(deadline time.Time)
}

// Control dispatch always uses the view that created the menu/button.
// A nested confirmation loop must not substitute a newer revision.
func (cb Callbacks) control(id int, v View) {
	switch id {
	case CmdOpen:
		if cb.Show != nil && v.Phase != "stopping" {
			cb.Show()
		}
	case CmdPause, CmdPauseHalf, CmdPauseHour, CmdPauseTomorrow:
		if cb.Pause != nil && v.Phase == "recording" {
			cb.Pause(v.CaptureRev, pauseFor[id])
		}
	case CmdResume:
		if cb.Resume != nil && v.Phase == "paused" {
			cb.Resume(v.CaptureRev)
		}
	case CmdRetry:
		if cb.Retry != nil && retryable(v) {
			cb.Retry(v.StatusRev)
		}
	case CmdKill:
		if cb.KillUI != nil && v.UIStuck && v.UIKillID != 0 {
			cb.KillUI(v.UIKillID)
		}
	case CmdExit:
		if cb.Exit != nil && v.Phase != "stopping" {
			cb.Exit()
		}
	case CmdDownload:
		if cb.OpenDownload != nil {
			cb.OpenDownload()
		}
	}
}

// The message thread owns the deadline even if underlying shutdown work
// cannot run yet. The supervisor still finishes asynchronously if allowed.
func (cb Callbacks) shutdown(deadline time.Time) {
	if cb.EndSession == nil {
		return
	}
	done := make(chan struct{})
	go func() { defer close(done); cb.EndSession(deadline) }()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}

// Backoff for icon registration, also used after Explorer restarts.
func retryDelay(attempt int) time.Duration {
	return min(time.Second<<min(attempt, 6), time.Minute)
}

// Label is the short state text used by the tooltip and the status window.
func Label(v View) string {
	if v.Phase == "paused" {
		return pausedText(v.Resumes, v.Language)
	}
	if t, ok := label(v); ok {
		return t.In(v.Language)
	}
	return v.Phase
}

func label(v View) (lang.Text, bool) {
	switch v.Phase {
	case "recording":
		return labelRecording, true
	case "consent_needed":
		return labelConsent, true
	case "standby":
		return labelStandby, true
	case "starting", "opening":
		return labelStarting, true
	case "reconfiguring":
		return labelApplying, true
	case "source_retry":
		return labelSourceRetry, true
	case "source_error":
		return labelSourceError, true
	case "storage_error":
		if v.Code == "close_failed" {
			return labelCloseFailed, true
		}
		if v.Code == "datadir" || v.Code == "lock" {
			return labelDataDir, true
		}
		return labelStorage, true
	case "recovery_needed":
		return labelRecovery, true
	case "config_error":
		return labelConfig, true
	case "stopping":
		switch v.Stop {
		case "reads":
			return labelEndingReads, true
		case "saving":
			return labelEndingSaving, true
		case "releasing":
			return labelReleasing, true
		case "failed":
			return labelEndingFailed, true
		}
		return labelStopping, true
	}
	return lang.Text{}, false
}

// pausedText says that recording is paused and, if it will, when it goes on.
func pausedText(resumes string, l lang.Lang) string {
	switch {
	case resumes == "":
		return labelPaused.In(l)
	case strings.Contains(resumes, ":"):
		return pausedUntilTime.Format(l, resumes)
	}
	return pausedUntilDay.Format(l, resumes)
}

// Tooltip is at most 127 UTF-16 units.
func Tooltip(v View) string {
	l := v.Language
	s := "OhMyTai · " + Label(v)
	if v.Today != "" {
		s += tipToday.In(l) + v.Today
	}
	if v.WriteBad {
		s += tipWrite.In(l)
	}
	if v.IPCFailed {
		s += tipIPC.In(l)
	}
	if v.ReadStalled {
		s += tipRead.In(l)
	}
	if v.SettingsBad {
		s += tipSettings.In(l)
	}
	if v.AutoMismatch {
		s += tipAutostart.In(l)
	}
	// In characters: a Chinese one may take two of the units, an English
	// text takes one each.
	most := 60
	if l == lang.EN {
		most = 127
	}
	r := []rune(s)
	if len(r) > most {
		r = append(r[:most-1], '…')
	}
	return string(r)
}

// Menu item identifiers.
const (
	CmdOpen = iota + 100
	CmdPause
	CmdResume
	CmdRetry
	CmdExit
	CmdStatus
	CmdKill
	CmdDownload
	CmdClose
	CmdPauseHalf
	CmdPauseHour
	CmdPauseTomorrow
)

// pauseFor is how long each pausing command pauses; CmdPause: until ended.
var pauseFor = map[int]string{CmdPauseHalf: "30m", CmdPauseHour: "1h", CmdPauseTomorrow: "tomorrow"}

// Item is one menu entry or status window button.
type Item struct {
	ID      int
	Text    string
	Enabled bool
	Sub     []Item // a submenu, instead of a command
}

// MenuItems is the tray menu for v. "开始记录…" only opens the consent page.
func MenuItems(v View) []Item {
	var out []Item
	l := v.Language
	open := doOpen.In(l)
	if v.Phase == "consent_needed" {
		open = doStart.In(l)
	}
	out = append(out, Item{ID: CmdOpen, Text: open, Enabled: v.Phase != "stopping"})
	switch v.Phase {
	case "recording":
		out = append(out, Item{Text: doPause.In(l), Enabled: true, Sub: []Item{
			{ID: CmdPauseHalf, Text: forHalf.In(l), Enabled: true},
			{ID: CmdPauseHour, Text: forHour.In(l), Enabled: true},
			{ID: CmdPauseTomorrow, Text: forMorrow.In(l), Enabled: true},
			{ID: CmdPause, Text: forGood.In(l), Enabled: true},
		}})
	case "paused":
		out = append(out, Item{ID: CmdResume, Text: doResume.In(l), Enabled: true})
	}
	if retryable(v) {
		out = append(out, Item{ID: CmdRetry, Text: doRetry.In(l), Enabled: true})
	}
	out = append(out, Item{ID: CmdStatus, Text: doStatus.In(l), Enabled: true})
	out = append(out, Item{})
	out = append(out, Item{ID: CmdExit, Text: doQuit.In(l), Enabled: v.Phase != "stopping"})
	return out
}

func retryable(v View) bool {
	switch v.Phase {
	case "source_error", "recovery_needed", "config_error":
		return true
	case "storage_error":
		return v.Code != "close_failed"
	}
	return false
}

// StatusButtons are the native status window's controls. Exit appears only
// when the tray is unavailable (the page never offers exit).
func StatusButtons(v View, trayOK bool) []Item {
	var out []Item
	l := v.Language
	switch v.Phase {
	case "recording":
		out = append(out, Item{ID: CmdPause, Text: doPause.In(l), Enabled: true})
	case "paused":
		out = append(out, Item{ID: CmdResume, Text: doResume.In(l), Enabled: true})
	}
	if retryable(v) {
		out = append(out, Item{ID: CmdRetry, Text: doRetry.In(l), Enabled: true})
	}
	if v.UIStuck && v.UIKillID != 0 {
		out = append(out, Item{ID: CmdKill, Text: doKill.In(l), Enabled: true})
	}
	if !v.WebView2OK && !v.WebView2Failed {
		out = append(out, Item{ID: CmdDownload, Text: doDownload.In(l), Enabled: true})
	}
	if !trayOK {
		if !v.UIDown && (v.WebView2OK || v.WebView2Failed) && !v.UIStuck && v.Phase != "stopping" {
			out = append(out, Item{ID: CmdOpen, Text: doMain.In(l), Enabled: true})
		}
		out = append(out, Item{ID: CmdExit, Text: doQuit.In(l), Enabled: v.Phase != "stopping"})
	}
	end := doClose
	if v.KeepStatus {
		end = doMinimize
	}
	out = append(out, Item{ID: CmdClose, Text: end.In(l), Enabled: true})
	return out
}

// ButtonWidth is how wide a button of the status window is for its text, in
// pixels at 96 dpi: a Chinese character takes about twice the room of a Latin
// one.
func ButtonWidth(text string) int {
	each := 8
	if strings.ContainsFunc(text, func(r rune) bool { return r >= 0x2e80 }) {
		each = 15
	}
	return 24 + each*len([]rune(text))
}

// Place is where a button of the status window goes, in pixels at 96 dpi.
type Place struct{ X, Y, W int }

// PlaceButtons puts them below the text, in rows.
func PlaceButtons(items []Item) []Place {
	out := make([]Place, len(items))
	x, y := 16, 226
	for i, it := range items {
		w := ButtonWidth(it.Text)
		if x+w > 450 {
			x, y = 16, y+38
		}
		out[i] = Place{x, y, w}
		x += w + 8
	}
	return out
}

// StatusHeight is how high the native status window is, in pixels at 96 dpi:
// room for two rows of buttons, and more by each further one.
func StatusHeight(places []Place) int {
	height := 355
	if n := len(places); n > 0 {
		height += max(0, places[n-1].Y-264)
	}
	return height
}

// StatusText is the body of the native status window.
func StatusText(v View) string {
	l := v.Language
	s := statusNow.In(l) + Label(v)
	if v.WebView2Failed {
		s += "\r\n\r\n" + statusWVFailed.In(l)
		if v.Phase == "consent_needed" {
			s += statusWVNoSetup.In(l)
		}
	} else if !v.WebView2OK {
		s += "\r\n\r\n" + statusWVMissing.In(l)
		if v.Phase == "consent_needed" {
			s += statusWVNeeded.In(l)
		}
	}
	if v.UIStuck {
		s += "\r\n\r\n" + statusStuck.In(l)
		if v.UIKillID != 0 {
			s += statusCanClose.In(l)
		} else {
			s += statusUnowned.In(l)
		}
	}
	if v.IPCFailed {
		s += "\r\n" + statusIPC.In(l)
	}
	if v.KeepStatus {
		s += "\r\n" + statusNoTray.In(l)
	}
	if v.SettingsBad {
		s += "\r\n" + statusUnsaved.In(l)
	}
	if v.AutoMismatch {
		s += "\r\n" + statusAutostart.In(l)
	}
	if v.RecoveryNotice != "" {
		s += "\r\n" + v.RecoveryNotice
	}
	if v.WriteState == "verifying" {
		s += "\r\n" + statusVerifying.In(l)
	}
	if v.WriteState == "failed" {
		s += "\r\n" + statusFailed.In(l)
	}
	if v.WriteFull {
		s += "\r\n" + statusBufferFull.In(l)
	} else if v.WriteNear {
		s += "\r\n" + statusBufferNear.In(l)
	}
	if v.WriteClass == "full" {
		s += "\r\n" + statusDiskFull.In(l)
	}
	if v.WriteDelayed {
		s += "\r\n" + statusDelayed.In(l)
	}
	if v.Lost > 0 {
		s += "\r\n" + statusLost.Format(l, v.Lost)
	}
	if v.Unconfirmed > 0 {
		s += "\r\n" + statusPending.Format(l, v.Unconfirmed)
	}
	if v.ReadStalled {
		s += "\r\n\r\n" + statusReadStall.In(l)
	}
	return s
}
