//go:build windows

package ui

import (
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"

	"ohmytai/desktop/internal/flyout"
	"ohmytai/desktop/internal/uilink"
)

// The panel's size in page pixels: the width is fixed, the height is what the
// page says it needs. gap is what it keeps from the taskbar.
const (
	panelWidth  = 300
	panelHeight = 360 // until the page has said
	panelGap    = 12
)

// screen is the desk's stage on Windows. All it does to a window it does on the
// window thread, in the order asked.
type screen struct {
	app  *application.App
	svc  *HostService
	link *uilink.Link
	desk *desk
	// panel is also looked at when a window says it is closing.
	panel atomic.Pointer[application.WebviewWindow]
	code  atomic.Int32
}

// panelView is what the panel's page is told when it comes and goes.
type panelView struct {
	Open     bool `json:"open"`
	Keyboard bool `json:"keyboard"`
}

func (s *screen) Main() {
	application.InvokeAsync(func() {
		if w := s.svc.win.Load(); w != nil {
			w.Restore()
			w.Show()
			w.Focus()
			return
		}
		look := s.svc.look
		s.svc.dark = look.opensDark(time.Now(), w32.IsCurrentlyDarkMode)
		w := s.app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name:             "main",
			Title:            "OhMyTai",
			Width:            1296,
			Height:           808,
			MinWidth:         720,
			MinHeight:        560,
			URL:              look.address(s.svc.language()),
			BackgroundColour: pane(look, s.svc.dark),
			Windows:          chrome(look, s.svc.dark),
		})
		s.svc.win.Store(w)
		w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
			if s.svc.win.CompareAndSwap(w, nil) {
				s.desk.mainClosed()
			}
		})
	})
}

func (s *screen) Load() {
	application.InvokeAsync(func() {
		if s.panel.Load() != nil {
			return
		}
		look := s.svc.look
		dark := look.opensDark(time.Now(), w32.IsCurrentlyDarkMode)
		windows := chrome(look, dark)
		windows.HiddenOnTaskbar = true
		w := s.app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name:                       "panel",
			Title:                      "OhMyTai",
			Width:                      panelWidth,
			Height:                     panelHeight,
			Frameless:                  true,
			AlwaysOnTop:                true,
			Hidden:                     true,
			DisableResize:              true,
			DefaultContextMenuDisabled: true,
			URL:                        look.panelAddress(s.svc.language()),
			BackgroundColour:           pane(look, dark),
			Windows:                    windows,
		})
		s.panel.Store(w)
		w.OnWindowEvent(events.Windows.WindowInactive, func(*application.WindowEvent) { s.desk.blur(time.Now()) })
		w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
			if s.panel.CompareAndSwap(w, nil) {
				s.desk.panelClosed()
			}
		})
	})
}

func (s *screen) Show(c flyout.Click, height int, fresh bool) {
	application.InvokeAsync(func() {
		w := s.panel.Load()
		if w == nil {
			return
		}
		w.SetPhysicalBounds(bounds(c, height))
		if !fresh {
			return
		}
		w.Show()
		w.Focus()
		s.app.Event.Emit("ohmytai:panel", panelView{Open: true, Keyboard: c.Keyboard})
	})
}

// bounds places a panel of the given page height, in the pixels of the monitor
// the icon is on.
func bounds(c flyout.Click, height int) application.Rect {
	monitor := w32.MonitorFromPoint((c.Icon.L+c.Icon.R)/2, (c.Icon.T+c.Icon.B)/2, w32.MONITOR_DEFAULTTONEAREST)
	info := w32.MONITORINFO{}
	info.CbSize = uint32(unsafe.Sizeof(info))
	var at flyout.Screen
	if w32.GetMonitorInfo(monitor, &info) {
		rect := func(r w32.RECT) flyout.Rect {
			return flyout.Rect{L: int(r.Left), T: int(r.Top), R: int(r.Right), B: int(r.Bottom)}
		}
		at = flyout.Screen{All: rect(info.RcMonitor), Work: rect(info.RcWork)}
	}
	var dpi, other w32.UINT
	if w32.GetDPIForMonitor(monitor, w32.MDT_EFFECTIVE_DPI, &dpi, &other) != 0 || dpi == 0 {
		dpi = 96
	}
	scaled := func(v int) int { return v * int(dpi) / 96 }
	width, tall, gap := scaled(panelWidth), scaled(height), scaled(panelGap)
	if room := at.Work.B - at.Work.T - 2*gap; room > 0 {
		tall = min(tall, room)
	}
	x, y := flyout.Place(c, at, width, tall, gap)
	return application.Rect{X: x, Y: y, Width: width, Height: tall}
}

func (s *screen) Hide() {
	application.InvokeAsync(func() {
		if w := s.panel.Load(); w != nil {
			w.Hide()
			s.app.Event.Emit("ohmytai:panel", panelView{})
		}
	})
}

func (s *screen) Drop() {
	application.InvokeAsync(func() {
		if w := s.panel.Swap(nil); w != nil {
			w.Close()
		}
	})
}

// Leave tells the background off the window thread, which must not wait.
func (s *screen) Leave(seen uint64) {
	go func() {
		s.link.Leaving(seen)
		application.InvokeAsync(s.app.Quit)
	}()
}

func (s *screen) Fail() {
	s.code.Store(ExitPanelFailed)
	application.InvokeAsync(s.app.Quit)
}

func (s *screen) After(d time.Duration, f func()) func() {
	t := time.AfterFunc(d, f)
	return func() { t.Stop() }
}

// What the panel's page asks of its window.

// PanelDrawn is the panel's page having drawn itself, height page pixels high.
func (h *HostService) PanelDrawn(height int) {
	if h.desk != nil {
		h.desk.drawn(height)
	}
}

// PanelClose is Esc in the panel.
func (h *HostService) PanelClose() {
	if h.desk != nil {
		h.desk.escape()
	}
}

// PanelMain is the panel's way to the main window.
func (h *HostService) PanelMain() {
	if h.desk != nil {
		h.desk.toMain()
	}
}
