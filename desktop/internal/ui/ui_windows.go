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
)

// Options for Run.
type Options struct {
	Build string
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
}

// Reply wraps a pipe result for the page.
type Reply struct {
	uilink.Ref
	Result json.RawMessage `json:"result,omitempty"`
	Error  *ipc.Error      `json:"error,omitempty"`
}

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
	p, err := h.app.Dialog.OpenFile().
		SetTitle("选择应用程序").
		AddFilter("应用程序 (*.exe)", "*.exe").
		CanChooseFiles(true).
		PromptForSingleSelection()
	if err != nil || p == "" {
		return nil
	}
	choice := appid.PickFile(p)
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
	values := appid.Choices(bounded, source)
	if i := h.link.Info(); i.Ref != ref || i.State != uilink.Connected || ctx.Err() != nil || !appid.Interactive() {
		return nil
	}
	return values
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
		if o.Activate != nil {
			o.Activate()
		}
		return ExitOK
	}
	defer m.Release()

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
			switch ev.N {
			case "ui.focus":
				if w := winP.Load(); w != nil {
					application.InvokeAsync(func() { w.Restore(); w.Show(); w.Focus() })
				}
			case "app.exiting":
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
			winutil.MessageBox("OhMyTai", "正在运行的 OhMyTai 是另一个版本。请从托盘退出后重新打开。", winutil.MBOK|winutil.MBIconWarning)
			return ExitBuildDiffer
		case errors.As(err, &bye):
			return ExitOK // ui_exists: the background is waiting for its own window
		}
		winutil.MessageBox("OhMyTai", "OhMyTai 后台未运行。请双击 OhMyTai 启动。", winutil.MBOK|winutil.MBIconWarning)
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
		winutil.MessageBox("OhMyTai", "无法核验 WebView2 运行时。请检查注册表和运行时文件的访问权限。", winutil.MBOK|winutil.MBIconError)
		return ExitInitFailed
	}
	if !probe.OK {
		link.Status("missing")
		if winutil.MessageBox("OhMyTai", "未检测到 Microsoft Edge WebView2 运行时，无法打开窗口。可在托盘或状态窗口核对后台状态。\n\n是否打开微软的 WebView2 下载页？", winutil.MBYesNo|winutil.MBIconWarning) == winutil.IDYes {
			winutil.OpenURL(webview2.DownloadURL)
		}
		return ExitNoWebView2
	}

	// The window owns only the WebView2 profile. Never let a failed path
	// lookup silently fall back to an executable-relative profile.
	layout, err := paths.Default()
	var unpin func()
	if err == nil {
		winutil.Pump(func() { unpin, err = paths.HoldUI(layout, sid) })
	}
	if err != nil {
		link.Status("failed")
		winutil.MessageBox("OhMyTai", "无法安全访问 WebView2 数据目录，窗口未打开。请检查应用目录的所有者、权限和路径。", winutil.MBOK|winutil.MBIconError)
		return ExitInitFailed
	}
	defer unpin()
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return ExitInitFailed
	}
	look := loadLook(layout.Look)
	svc := &HostService{link: link, win: &winP, image: image, sid: sid, build: o.Build, dataDir: layout.Dir, look: look, lookPath: layout.Look,
		dark: look.opensDark(time.Now(), w32.IsCurrentlyDarkMode)}
	// step 5
	app := application.New(application.Options{
		Name:        "OhMyTai",
		Description: "OhMyTai",
		Services:    []application.Service{application.NewService(svc)},
		Assets:      application.AssetOptions{Handler: application.BundledAssetFileServer(sub)},
		Windows:     application.WindowsOptions{WebviewUserDataPath: layout.WebView2},
		ErrorHandler: func(err error) {
			if svc.ready.Load() {
				return // after ui.ready Wails handles its own recoverable errors
			}
			// §4.4: any error before ui.ready is an initialisation failure.
			link.Status("failed")
			winutil.MessageBox("OhMyTai", "无法初始化 WebView2，窗口不能打开。可在托盘或状态窗口核对后台状态。", winutil.MBOK|winutil.MBIconError)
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
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "OhMyTai",
		Width:            1296,
		Height:           808,
		MinWidth:         720,
		MinHeight:        560,
		URL:              look.address(),
		BackgroundColour: pane(look, svc.dark),
		Windows:          chrome(look, svc.dark),
	})
	winP.Store(win)
	if err := app.Run(); err != nil {
		return ExitInitFailed
	}
	return ExitOK
}
