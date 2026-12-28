//go:build windows

// Package ui is the --ui window process (01-design §4.3). It is the only
// package that imports Wails. It holds no data: every value comes from the
// background over the -ui pipe; it never opens the database and never
// starts the background by itself.
package ui

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/instance"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/langfile"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/uilink"
	"ohmytai/desktop/internal/webview2"
	"ohmytai/desktop/internal/winutil"
)

//go:embed all:dist
var dist embed.FS

// Exit codes (01-design §4.3).
const (
	ExitOK          = 0
	ExitInitFailed  = 1 // Wails failed before ui.ready (os.Exit(1) by Wails)
	ExitNoBg        = 2
	ExitNoWebView2  = 3
	ExitBuildDiffer = 4
	ExitPanelFailed = 5 // the tray panel did not come up
)

// Options for Run.
type Options struct {
	Build string
	// Panel: the process was started for the tray panel, not the main window.
	Panel bool
	// Activate sends ui.show over -ctl (used when another window exists).
	Activate func() int
}

// HostService is the only bound service. The page calls it through
// /wails/runtime.js as ohmytai/desktop/internal/ui.HostService.<Method>.
type HostService struct {
	link    *uilink.Link
	app     *application.App
	win     *atomic.Pointer[application.WebviewWindow]
	image   string
	sid     string
	build   string
	dataDir string
	ready   atomic.Bool
	listing atomic.Bool
	dark    bool  // how the window looks; used on its own thread only
	look    *Look // what the user chose, or nil; likewise

	lookPath string
	saving   sync.Mutex // orders the saves of the look

	languagePath string // where the choice of language is kept

	desk *desk // set before the window thread runs
}

// Reply wraps a pipe result for the page.
type Reply struct {
	uilink.Ref
	Result json.RawMessage `json:"result,omitempty"`
	Error  *ipc.Error      `json:"error,omitempty"`
}

// language is the one in force now, for what this process says itself.
func (h *HostService) language() lang.Lang { return langfile.At(h.languagePath, winutil.UILanguage()) }

// Call forwards one allowed method. A cancel from the page cancels ctx,
// which sends cancel{id} on the pipe.
func (h *HostService) Call(ctx context.Context, method string, params json.RawMessage, ref uilink.Ref) Reply {
	r, e := h.link.CallFor(ctx, method, params, ref)
	if method == "ui.ready" && e == nil {
		h.ready.Store(true)
	}
	return Reply{Ref: ref, Result: r, Error: e}
}

// Connection returns the banner state.
func (h *HostService) Connection() uilink.ConnInfo { return h.link.Info() }

// Reconnect retries the pipe at once.
func (h *HostService) Reconnect() { h.link.Retry() }

// StartBackground runs "<exe> --background" only when the user clicked the
// banner button, the window has been disconnected for 10 s and the
// election mutex is gone (§6.3).
func (h *HostService) StartBackground(ref uilink.Ref) bool {
	i := h.link.Info()
	if i.Ref != ref || !i.CanStart || instance.Exists(instance.BgName(h.sid)) {
		return false
	}
	cmd := exec.Command(h.image, "--background")
	if cmd.Start() != nil {
		return false
	}
	_ = cmd.Process.Release()
	return true
}

// PickApp and ListApps are explicit, local choices. They never post an
// observation or a settings change. Only the reduced values reach the page.
func (h *HostService) PickApp(ctx context.Context, ref uilink.Ref) *appid.Choice {
	if !h.listing.CompareAndSwap(false, true) {
		return nil
	}
	defer h.listing.Store(false)
	if _, err := h.link.CallFor(ctx, "settings.get", json.RawMessage("{}"), ref); err != nil || !appid.Interactive() {
		return nil
	}
	l := h.language()
	p, err := h.app.Dialog.OpenFile().
		SetTitle(pickApp.In(l)).
		AddFilter(appFiles.In(l), "*.exe").
		CanChooseFiles(true).
		PromptForSingleSelection()
	if err != nil || p == "" {
		return nil
	}
	choice := appid.PickFile(p, l)
	if i := h.link.Info(); i.Ref != ref || i.State != uilink.Connected || ctx.Err() != nil || !appid.Interactive() {
		return nil
	}
	return choice
}

func (h *HostService) ListApps(ctx context.Context, source string, ref uilink.Ref) []appid.Choice {
	if source != "running" && source != "system" || !h.listing.CompareAndSwap(false, true) {
		return nil
	}
	defer h.listing.Store(false)
	if _, err := h.link.CallFor(ctx, "settings.get", json.RawMessage("{}"), ref); err != nil || !appid.Interactive() {
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	values := appid.Choices(bounded, source, h.language())
	if i := h.link.Info(); i.Ref != ref || i.State != uilink.Connected || ctx.Err() != nil || !appid.Interactive() {
		return nil
	}
	return values
}

// Backup, ExportCSV and ChooseBackup show the window's own dialog and start
// the data job on the file picked there; the page never names a path. They
// return nil when nothing was picked.
func (h *HostService) Backup(ctx context.Context, ref uilink.Ref) *Reply {
	return h.picked(ctx, "data.backup", nil, ref, func() (string, error) {
		l := h.language()
		path, err := h.app.Dialog.SaveFile().
			SetMessage(backupHolds.In(l)).
			SetFilename(backupName(time.Now(), l)).
			AddFilter(backupFiles.In(l)+" (*"+backupExtension+")", "*"+backupExtension).
			AttachToWindow(h.window()).
			PromptForSingleSelection()
		return saveAs(path, backupExtension), err
	})
}

func (h *HostService) ExportCSV(ctx context.Context, kind, from, to string, ref uilink.Ref) *Reply {
	return h.picked(ctx, "data.export", map[string]string{"kind": kind, "from": from, "to": to}, ref, func() (string, error) {
		l := h.language()
		path, err := h.app.Dialog.SaveFile().
			SetMessage(csvHolds.In(l)).
			SetFilename(exportName(kind, from, to, l)).
			AddFilter(csvFiles.In(l), "*.csv").
			AttachToWindow(h.window()).
			PromptForSingleSelection()
		return saveAs(path, ".csv"), err
	})
}

func (h *HostService) ChooseBackup(ctx context.Context, ref uilink.Ref) *Reply {
	return h.picked(ctx, "data.inspect", nil, ref, func() (string, error) {
		l := h.language()
		return h.app.Dialog.OpenFile().
			SetTitle(pickBackup.In(l)).
			AddFilter(backupFiles.In(l)+" (*"+backupExtension+")", "*"+backupExtension).
			CanChooseFiles(true).
			AttachToWindow(h.window()).
			PromptForSingleSelection()
	})
}

func (h *HostService) window() application.Window {
	if w := h.win.Load(); w != nil {
		return w
	}
	return nil
}

// picked runs one dialog at a time.
func (h *HostService) picked(ctx context.Context, method string, params map[string]string, ref uilink.Ref, dialog func() (string, error)) *Reply {
	if !h.listing.CompareAndSwap(false, true) {
		return nil
	}
	defer h.listing.Store(false)
	r, e := h.link.Picked(ctx, method, params, ref, func() string {
		if !appid.Interactive() {
			return ""
		}
		p, err := dialog()
		if err != nil || !appid.Interactive() {
			return ""
		}
		return p
	})
	if r == nil && e == nil {
		return nil
	}
	return &Reply{Ref: ref, Result: r, Error: e}
}

// SavedLook reads the look again, which restoring a backup may have replaced,
// and takes its panes. Nil: nothing is chosen.
func (h *HostService) SavedLook() *Look {
	h.saving.Lock()
	defer h.saving.Unlock()
	l := loadLook(h.lookPath)
	application.InvokeAsync(func() {
		h.look = l
		if w := h.win.Load(); w != nil {
			w.SetBackgroundColour(pane(h.look, h.dark))
		}
	})
	return l
}

// SetLook keeps the user's choice of colours for the next start and takes its
// panes at once. It reports whether the choice is saved.
func (h *HostService) SetLook(l Look) bool {
	h.saving.Lock()
	defer h.saving.Unlock()
	if !saveLook(h.lookPath, l) {
		return false
	}
	application.InvokeAsync(func() {
		h.look = &l
		if w := h.win.Load(); w != nil {
			w.SetBackgroundColour(pane(h.look, h.dark))
		}
	})
	return true
}

// About returns purely local version and platform details for the Settings page.
func (h *HostService) About() AboutInfo {
	return aboutInfo(h.build, h.dataDir)
}

// OpenDataDir opens this app's verified local data directory in Explorer.
// It never accepts any path argument from the page.
func (h *HostService) OpenDataDir() bool {
	if h.dataDir == "" || h.sid == "" {
		return false
	}
	done, err := paths.HoldRoot(paths.In(h.dataDir), h.sid)
	if err != nil {
		return false
	}
	defer done()
	return winutil.OpenDir(h.dataDir)
}

// OpenLink opens an allowlisted project URL in the system browser.
func (h *HostService) OpenLink(key string) bool {
	u, ok := resolveLink(key)
	if !ok {
		return false
	}
	return winutil.OpenURL(u)
}

// Light carries the colour at the top of the page on into the title bar. The
// page calls it when it opens and at every change, which by day is about once
// a minute. With sunset and sunrise the whole window turns dark or light. The
// page shows the name and the mark itself right below, so the bar repeats
// neither: its text takes the bar's colour. The window keeps its title for the
// taskbar and for assistive tools. Windows 10 knows a dark and a light title
// bar but no colours; a high contrast theme keeps its own.
func (h *HostService) Light(top string, dark bool) {
	r, g, b, ok := rgb(top)
	if !ok {
		return
	}
	application.InvokeAsync(func() {
		w := h.win.Load()
		if w == nil || w32.IsCurrentlyHighContrastMode() {
			return
		}
		hwnd := uintptr(w.NativeWindow())
		if hwnd == 0 {
			return
		}
		if h.dark != dark {
			h.dark = dark
			w32.SetTheme(hwnd, dark)
			w.SetBackgroundColour(pane(h.look, dark))
		}
		colour := *application.NewRGBPtr(r, g, b)
		w32.SetTitleBarColour(hwnd, colour)
		w32.SetTitleTextColour(hwnd, colour)
	})
}

func pane(l *Look, dark bool) application.RGBA {
	return application.NewRGB(l.pane(dark))
}

// chrome is how the window opens: all of it in that colour.
func chrome(look *Look, dark bool) application.WindowsWindow {
	c := pane(look, dark)
	colour := application.NewRGBPtr(c.Red, c.Green, c.Blue)
	bar := &application.WindowTheme{TitleBarColour: colour, TitleTextColour: colour}
	theme := application.Light
	if dark {
		theme = application.Dark
	}
	return application.WindowsWindow{
		Theme:       theme,
		DisableIcon: true,
		CustomTheme: application.ThemeSettings{LightModeActive: bar, LightModeInactive: bar, DarkModeActive: bar, DarkModeInactive: bar},
	}
}

// Run executes the window process and returns its exit code.
func Run(o Options) int {
	sid, err := winutil.UserSID()
	if err != nil {
		return ExitInitFailed
	}
	session, err := winutil.SessionID()
	if err != nil || session == 0 {
		return ExitInitFailed
	}
	image, err := winutil.ImagePath()
	if err != nil || image == "" {
		return ExitInitFailed
	}

	// step 1: one window per session
	m, owned, err := instance.Create(instance.UIName(sid))
	if err != nil {
		return ExitInitFailed
	}
	if !owned {
		m.Release()
		// The window that is there gets the click from the background.
		if o.Activate != nil && !o.Panel {
			o.Activate()
		}
		return ExitOK
	}
	defer m.Release()

	// Where the data is, as a path only: nothing is checked or opened yet.
	layout, layoutErr := paths.Default()
	say := func(t lang.Text) string { return t.In(langfile.At(layout.Language, winutil.UILanguage())) }

	// A process started for the panel says nothing by itself: it ends, and the
	// background opens the main window, which does.
	tell := func(text string, flags uint32) int {
		if o.Panel {
			return 0
		}
		return winutil.MessageBox("OhMyTai", text, flags)
	}

	var requests inbox
	var appP atomic.Pointer[application.App]
	var winP atomic.Pointer[application.WebviewWindow]
	emit := func(name string, data any) {
		if a := appP.Load(); a != nil {
			a.Event.Emit(name, data)
		}
	}
	link := uilink.New(uilink.Deps{
		Build: o.Build,
		Dial: func(timeout time.Duration) (ipc.Conn, error) {
			c, _, err := ipc.DialPipe(ipc.PipeName(sid, session, ipc.PipeUI), timeout, session, image)
			return c, err
		},
		BgExists: func() bool { return instance.Exists(instance.BgName(sid)) },
		OnEvent: func(ev uilink.Event) {
			requests.take(ev.N, ev.P)
			if ev.N == "app.exiting" {
				if a := appP.Load(); a != nil {
					application.InvokeAsync(a.Quit)
				}
			}
			emit("ohmytai:evt", ev)
		},
		OnConn: func(i uilink.ConnInfo) { emit("ohmytai:conn", i) },
	})

	// steps 2-3: connect and say hello. Until Wails runs its message loop,
	// anything that waits goes through Pump.
	winutil.Pump(func() { err = link.Start(5 * time.Second) })
	if err != nil {
		var bye *ipc.ErrBye
		switch {
		case errors.As(err, &bye) && bye.Code == "build_mismatch":
			tell(say(otherBuild), winutil.MBOK|winutil.MBIconWarning)
			return ExitBuildDiffer
		case errors.As(err, &bye):
			return ExitOK // ui_exists: the background is waiting for its own window
		}
		tell(say(noBackground), winutil.MBOK|winutil.MBIconWarning)
		return ExitNoBg
	}
	defer link.Close()
	if link.Info().State == uilink.Exiting {
		return ExitOK
	}

	// step 4: same criteria as the Wails loader
	var probe webview2.Result
	winutil.Pump(func() { probe = webview2.System() })
	if probe.Err != nil {
		link.Status("failed")
		tell(say(probeFailed), winutil.MBOK|winutil.MBIconError)
		return ExitInitFailed
	}
	if !probe.OK {
		link.Status("missing")
		if tell(say(webviewMissing), winutil.MBYesNo|winutil.MBIconWarning) == winutil.IDYes {
			winutil.OpenURL(webview2.DownloadURL)
		}
		return ExitNoWebView2
	}

	// The window owns only the WebView2 profile. Never let a failed path
	// lookup silently fall back to an executable-relative profile.
	err = layoutErr
	var unpin func()
	if err == nil {
		winutil.Pump(func() { unpin, err = paths.HoldUI(layout, sid) })
	}
	if err != nil {
		link.Status("failed")
		tell(say(profileUnsafe), winutil.MBOK|winutil.MBIconError)
		return ExitInitFailed
	}
	defer unpin()
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return ExitInitFailed
	}
	look := loadLook(layout.Look)
	svc := &HostService{link: link, win: &winP, image: image, sid: sid, build: o.Build, dataDir: layout.Dir, look: look, lookPath: layout.Look, languagePath: layout.Language,
		dark: look.opensDark(time.Now(), w32.IsCurrentlyDarkMode)}
	// step 5
	app := application.New(application.Options{
		Name:        "OhMyTai",
		Description: "OhMyTai",
		Services:    []application.Service{application.NewService(svc)},
		Assets:      application.AssetOptions{Handler: application.BundledAssetFileServer(sub)},
		// The desk ends the process: a hidden panel must not, and the
		// background is told first.
		Windows: application.WindowsOptions{WebviewUserDataPath: layout.WebView2, DisableQuitOnLastWindowClosed: true},
		ErrorHandler: func(err error) {
			if svc.ready.Load() {
				return // after ui.ready Wails handles its own recoverable errors
			}
			// §4.4: any error before ui.ready is an initialisation failure.
			link.Status("failed")
			tell(say(webviewFailed), winutil.MBOK|winutil.MBIconError)
		},
	})
	svc.app = app
	appP.Store(app)
	// A shutdown delivered during preflight had no Wails target. Once
	// published, the callback can also queue Quit before the main loop.
	if link.Info().State == uilink.Exiting {
		return ExitOK
	}
	// step 6
	onScreen := &screen{app: app, svc: svc, link: link}
	svc.desk = newDesk(onScreen)
	onScreen.desk = svc.desk
	svc.desk.start(o.Panel)
	requests.open(svc.desk)
	if err := app.Run(); err != nil {
		return ExitInitFailed
	}
	return int(onScreen.code.Load())
}
