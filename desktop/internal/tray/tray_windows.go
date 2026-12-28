//go:build windows

package tray

import (
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"ohmytai/desktop/internal/winutil"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	wts      = windows.NewLazySystemDLL("wtsapi32.dll")

	pRegisterClassExW         = user32.NewProc("RegisterClassExW")
	pCreateWindowExW          = user32.NewProc("CreateWindowExW")
	pDefWindowProcW           = user32.NewProc("DefWindowProcW")
	pDestroyWindow            = user32.NewProc("DestroyWindow")
	pGetMessageW              = user32.NewProc("GetMessageW")
	pTranslateMessage         = user32.NewProc("TranslateMessage")
	pDispatchMessageW         = user32.NewProc("DispatchMessageW")
	pIsDialogMessageW         = user32.NewProc("IsDialogMessageW")
	pPostMessageW             = user32.NewProc("PostMessageW")
	pPostQuitMessage          = user32.NewProc("PostQuitMessage")
	pRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	pSetTimer                 = user32.NewProc("SetTimer")
	pKillTimer                = user32.NewProc("KillTimer")
	pCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	pAppendMenuW              = user32.NewProc("AppendMenuW")
	pTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	pDestroyMenu              = user32.NewProc("DestroyMenu")
	pSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	pGetCursorPos             = user32.NewProc("GetCursorPos")
	pLoadIconW                = user32.NewProc("LoadIconW")
	pLoadImageW               = user32.NewProc("LoadImageW")
	pLoadCursorW              = user32.NewProc("LoadCursorW")
	pShowWindow               = user32.NewProc("ShowWindow")
	pSetWindowTextW           = user32.NewProc("SetWindowTextW")
	pSendMessageW             = user32.NewProc("SendMessageW")
	pSetWindowPos             = user32.NewProc("SetWindowPos")
	pDeleteObject             = gdi32.NewProc("DeleteObject")
	pRegisterSession          = wts.NewProc("WTSRegisterSessionNotification")
	pUnregisterSession        = wts.NewProc("WTSUnRegisterSessionNotification")
	pShutdownBlockReasonCrt   = user32.NewProc("ShutdownBlockReasonCreate")
	pShutdownBlockReasonDstry = user32.NewProc("ShutdownBlockReasonDestroy")
	pGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
	pGetLastInputInfo         = user32.NewProc("GetLastInputInfo")
	pGetTickCount             = kernel32.NewProc("GetTickCount")
	pShellNotifyIconGetRect   = shell32.NewProc("Shell_NotifyIconGetRect")
	pSHAppBarMessage          = shell32.NewProc("SHAppBarMessage")
	pShellNotifyIconW         = shell32.NewProc("Shell_NotifyIconW")
	pGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
	pCreateFontW              = gdi32.NewProc("CreateFontW")
	pGetSysColorBrush         = user32.NewProc("GetSysColorBrush")
)

const (
	wmDestroy          = 0x0002
	wmClose            = 0x0010
	wmQueryEndSession  = 0x0011
	wmEndSession       = 0x0016
	wmSettingChange    = 0x001A
	wmTimeChange       = 0x001E
	wmCommand          = 0x0111
	wmTimer            = 0x0113
	wmPowerBroadcast   = 0x0218
	wmDpiChanged       = 0x02E0
	wmSessionChange    = 0x02B1
	wmContextMenu      = 0x007B
	wmMouseMove        = 0x0200
	abmGetTaskbarPos   = 0x5
	mfPopup            = 0x10
	wmSetFont          = 0x0030
	wmApp              = 0x8000
	wmNull             = 0x0000
	msgTray            = wmApp + 0
	msgUpdate          = wmApp + 1
	msgStatus          = wmApp + 2
	msgQuit            = wmApp + 3
	msgBalloon         = wmApp + 4
	nimAdd             = 0
	nimModify          = 1
	nimDelete          = 2
	nimSetVersion      = 4
	nifMessage         = 0x1
	nifIcon            = 0x2
	nifTip             = 0x4
	nifInfo            = 0x10
	nifShowTip         = 0x80
	niifWarning        = 0x2
	niifQuiet          = 0x1 | 0x10 | 0x80 // info, no sound, not during quiet time
	pbtResumeAutomatic = 0x12
	mfString           = 0x0
	mfGrayed           = 0x1
	mfSeparator        = 0x800
	tpmReturnCmd       = 0x100
	tpmRightButton     = 0x2
	tpmNoNotify        = 0x80
	wsOverlapped       = 0x00000000
	wsCaption          = 0x00C00000
	wsSysMenu          = 0x00080000
	wsMinimizeBox      = 0x00020000
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsTabStop          = 0x00010000
	wsExTopmost        = 0x00000008
	wsExDlgModalFrame  = 0x00000001
	bsPushButton       = 0x0
	wsDisabled         = 0x08000000
	wsVScroll          = 0x00200000
	esMultiLine        = 0x0004
	esReadOnly         = 0x0800
	swpNoMove          = 0x0002
	swpNoZOrder        = 0x0004
	swpNoActivate      = 0x0010
	swShow             = 5
	swMinimize         = 6
	swRestore          = 9
	idiApplication     = 32512
	idcArrow           = 32512
	timerAdd           = 1
	timerZone          = 2
	colorBtnFace       = 15
	imageIcon          = 1
	lrDefaultSize      = 0x40
	lrShared           = 0x8000
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type point struct{ X, Y int32 }

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUIDItem        windows.GUID
	BalloonIcon     uintptr
}

// Tray is the running tray thread.
type Tray struct {
	cb         Callbacks
	mu         sync.Mutex
	view       View
	hwnd       uintptr
	status     uintptr // native status window, 0 when closed
	label      uintptr
	buttons    map[uintptr]int
	shown      View
	ending     bool
	font       uintptr
	icon       uintptr
	tip        string // shown by Explorer
	added      atomic.Bool
	retryN     int
	firstTry   time.Time
	taskbar    uint32
	balloon    [2]string
	quiet      bool // that balloon makes no sound
	unsaid     bool // the balloon still waits for the icon
	clicks     clicks
	hovered    time.Time
	away       bool // the session is locked or shown nowhere
	ready      chan struct{}
	done       chan struct{}
	proc       uintptr
	watching   bool
	checking   atomic.Bool
	fallback   atomic.Bool
	stateMu    sync.Mutex
	stateRev   atomic.Uint64
	statusText string
	title      string // of the status window
	items      []Item
	dpi        uintptr
}

// New constructs the callbacks before the loop or a pipe can use the tray.
func New(cb Callbacks) *Tray {
	return &Tray{cb: cb, ready: make(chan struct{}), done: make(chan struct{})}
}

func (t *Tray) Start() {
	go t.loop()
	<-t.ready
}

func (t *Tray) snapshot() View {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.view
}

func u16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func (t *Tray) loop() {
	runtime.LockOSThread()
	defer close(t.done)
	failed := func() {
		t.state("unavailable")
		close(t.ready)
	}
	inst, _, _ := pGetModuleHandleW.Call(0)
	if inst == 0 {
		failed()
		return
	}
	t.proc = windows.NewCallback(t.wndProc)
	// The exe's icon resource (id 1, written by the build), else the stock one.
	t.icon, _, _ = pLoadImageW.Call(inst, 1, imageIcon, 0, 0, lrDefaultSize|lrShared)
	if t.icon == 0 {
		t.icon, _, _ = pLoadIconW.Call(0, idiApplication)
		if t.icon == 0 {
			failed()
			return
		}
	}
	cursor, _, _ := pLoadCursorW.Call(0, idcArrow)
	bg, _, _ := pGetSysColorBrush.Call(colorBtnFace)
	for _, name := range []string{"OhMyTai.Tray", "OhMyTai.Status"} {
		wc := wndClassEx{WndProc: t.proc, Instance: inst, Icon: t.icon, Cursor: cursor, Background: bg, ClassName: u16(name), IconSm: t.icon}
		wc.Size = uint32(unsafe.Sizeof(wc))
		if r, _, _ := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			failed()
			return
		}
	}
	r, _, _ := pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
	if r == 0 {
		failed()
		return
	}
	t.taskbar = uint32(r)
	// A hidden top-level window (message-only windows miss TaskbarCreated).
	t.hwnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(u16("OhMyTai.Tray"))), uintptr(unsafe.Pointer(u16("OhMyTai"))),
		wsOverlapped, 0, 0, 0, 0, 0, 0, inst, 0)
	if t.hwnd == 0 {
		failed()
		return
	}
	defer func() {
		if t.watching {
			pUnregisterSession.Call(t.hwnd)
		}
		if t.added.Swap(false) {
			n := t.nid()
			pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&n)))
		}
		if t.status != 0 {
			pDestroyWindow.Call(t.status)
		}
		pDestroyWindow.Call(t.hwnd)
	}()
	close(t.ready)
	t.watchSession()
	t.restartIcon()
	if id, _, _ := pSetTimer.Call(t.hwnd, timerZone, 60_000, 0); id == 0 {
		t.log("tray_timer_failed")
	}
	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			if int32(r) < 0 {
				t.state("unavailable")
				t.log("tray_loop_failed")
			}
			return
		}
		if t.status != 0 {
			if d, _, _ := pIsDialogMessageW.Call(t.status, uintptr(unsafe.Pointer(&m))); d != 0 {
				continue
			}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (t *Tray) log(code string, args ...any) {
	if t.cb.Logf != nil {
		go t.cb.Logf(code, args...)
	}
}

func (t *Tray) watchSession() {
	if t.watching || pRegisterSession.Find() != nil || pUnregisterSession.Find() != nil {
		return
	}
	r, _, _ := pRegisterSession.Call(t.hwnd, 0) // NOTIFY_FOR_THIS_SESSION
	t.watching = r != 0
	if !t.watching {
		t.log("tray_session_watch_failed")
	}
}

func (t *Tray) checkZone() {
	if t.cb.ZoneCheck != nil && t.checking.CompareAndSwap(false, true) {
		go func() { defer t.checking.Store(false); t.cb.ZoneCheck() }()
	}
}

func (t *Tray) restartIcon() {
	pKillTimer.Call(t.hwnd, timerAdd)
	t.firstTry = time.Now()
	t.retryN = 0
	t.addIcon()
}

func (t *Tray) wake() {
	if t.added.Load() {
		t.modify()
	} else {
		t.restartIcon()
	}
	t.checkZone()
	if t.cb.Wake != nil {
		go t.cb.Wake()
	}
}

func (t *Tray) nid() notifyIconData {
	var n notifyIconData
	n.Size = uint32(unsafe.Sizeof(n))
	n.Wnd = t.hwnd
	n.ID = 1
	return n
}

// addIcon tries NIM_ADD + NIM_SETVERSION; on failure it backs off 1, 2, 4,
// 8 s up to 60 s for 10 minutes (01-design §6.6).
func (t *Tray) addIcon() {
	t.mu.Lock()
	v := t.view
	t.mu.Unlock()
	n := t.nid()
	n.Flags = nifMessage | nifIcon | nifTip | nifShowTip
	n.CallbackMessage = msgTray
	n.Icon = t.icon
	tip := Tooltip(v)
	copy(n.Tip[:127], windows.StringToUTF16(tip))
	r, _, _ := pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		// already present after a restart of ours? try modify
		r, _, _ = pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&n)))
	}
	if r != 0 {
		n.Version = 4
		r, _, _ = pShellNotifyIconW.Call(nimSetVersion, uintptr(unsafe.Pointer(&n)))
		if r == 0 {
			pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&n)))
		}
	}
	if r != 0 {
		if t.retryN > 0 {
			t.log("tray_restored retries=%d", t.retryN)
		}
		t.added.Store(true)
		t.tip = tip
		t.retryN = 0
		pKillTimer.Call(t.hwnd, timerAdd)
		t.state("ok")
		t.showBalloon() // one asked for before the taskbar was ready
		return
	}
	t.added.Store(false)
	if time.Since(t.firstTry) > 10*time.Minute {
		t.state("unavailable")
		t.log("tray_unavailable retries=%d", t.retryN)
		return
	}
	t.state("retrying")
	d := retryDelay(t.retryN)
	t.retryN++
	t.log("tray_retry count=%d", t.retryN)
	if id, _, _ := pSetTimer.Call(t.hwnd, timerAdd, uintptr(d/time.Millisecond), 0); id == 0 {
		t.state("unavailable")
		t.log("tray_retry_timer_failed")
	}
}

func (t *Tray) state(s string) {
	if t.cb.TrayState != nil {
		rev := t.stateRev.Add(1)
		go func() {
			t.stateMu.Lock()
			defer t.stateMu.Unlock()
			if t.stateRev.Load() == rev {
				t.cb.TrayState(s)
			}
		}()
	}
}

// modify also proves that the icon still exists.
func (t *Tray) modify() {
	if !t.added.Load() {
		return
	}
	tip := Tooltip(t.snapshot())
	n := t.nid()
	n.Flags = nifTip | nifShowTip | nifIcon
	n.Icon = t.icon
	copy(n.Tip[:127], windows.StringToUTF16(tip))
	if r, _, _ := pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&n))); r == 0 {
		t.added.Store(false)
		t.restartIcon()
		return
	}
	t.tip = tip
}

func (t *Tray) showBalloon() {
	if !t.added.Load() {
		return
	}
	t.mu.Lock()
	b, quiet, unsaid := t.balloon, t.quiet, t.unsaid
	t.unsaid = false
	t.mu.Unlock()
	if !unsaid {
		return
	}
	n := t.nid()
	n.Flags = nifInfo
	n.InfoFlags = niifWarning
	if quiet {
		n.InfoFlags = niifQuiet
	}
	copy(n.InfoTitle[:63], windows.StringToUTF16(b[0]))
	copy(n.Info[:255], windows.StringToUTF16(b[1]))
	pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&n)))
}

func (t *Tray) wndProc(hwnd, m, wp, lp uintptr) uintptr {
	switch uint32(m) {
	case msgTray:
		switch event := uint32(lp & 0xFFFF); event {
		case wmContextMenu:
			t.menu()
		case wmMouseMove:
			if now := time.Now(); t.cb.Hover != nil && now.Sub(t.hovered) >= 5*time.Second {
				t.hovered = now
				go t.cb.Hover()
			}
		default:
			switch what, click := t.clicks.on(event, time.Now()); {
			case what == useMain || what == usePanel && t.cb.Panel == nil:
				t.do(CmdOpen, t.snapshot())
			case what == usePanel && t.snapshot().Phase != "stopping":
				click.Icon, click.Bar = t.iconRect(wp), taskbarRect()
				go t.cb.Panel(click)
			}
		}
		return 0
	case msgUpdate:
		// The view changes every second while recording. Explorer has to
		// answer each call, so it only hears about a new text.
		if Tooltip(t.snapshot()) != t.tip {
			t.modify()
		}
		t.refreshStatus()
		return 0
	case msgStatus:
		t.openStatus()
		return 0
	case msgBalloon:
		t.showBalloon()
		return 0
	case msgQuit:
		pPostQuitMessage.Call(0)
		return 0
	case wmTimer:
		switch wp {
		case timerAdd:
			pKillTimer.Call(t.hwnd, timerAdd)
			if !t.added.Load() {
				t.addIcon()
			}
		case timerZone:
			// An unchanged text is not sent again, so a lost icon shows up here.
			t.modify()
			t.watchSession()
			t.checkZone()
			if t.cb.Minute != nil {
				go t.cb.Minute(!t.away && idle() < 5*time.Minute)
			}
		}
		return 0
	case wmTimeChange, wmSettingChange:
		t.checkZone()
		if uint32(m) == wmTimeChange && t.cb.Wake != nil {
			go t.cb.Wake()
		}
	case wmSessionChange:
		switch wp {
		case windows.WTS_SESSION_LOCK, windows.WTS_CONSOLE_DISCONNECT, windows.WTS_REMOTE_DISCONNECT:
			t.away = true
		case windows.WTS_CONSOLE_CONNECT, windows.WTS_REMOTE_CONNECT:
			t.away = false
		case windows.WTS_SESSION_UNLOCK:
			t.away = false
			t.wake()
		}
		return 0
	case wmPowerBroadcast:
		if wp == pbtResumeAutomatic || wp == 6 || wp == 7 {
			t.wake()
		}
		return 1
	case wmDpiChanged:
		if hwnd == t.status && t.status != 0 {
			t.resizeStatus(wp & 0xffff)
		}
		return 0
	case wmQueryEndSession:
		return 1 // never block shutdown
	case wmEndSession:
		if wp != 0 && !t.ending {
			deadline := time.Now().Add(4 * time.Second)
			t.ending = true
			pShutdownBlockReasonCrt.Call(t.hwnd, uintptr(unsafe.Pointer(u16(blockReason.In(t.snapshot().Language)))))
			t.cb.shutdown(deadline)
			pShutdownBlockReasonDstry.Call(t.hwnd)
		}
		return 0
	case wmCommand:
		if hwnd == t.status {
			// Only a click on a currently displayed button may act.
			if id, ok := t.buttons[lp]; ok && uintptr(id) == wp {
				t.do(id, t.shown)
			}
			return 0
		}
	case wmClose:
		if hwnd == t.hwnd {
			return 0
		}
		if hwnd == t.status {
			t.dismissStatus()
			return 0
		}
	case wmDestroy:
		if hwnd == t.status {
			t.status, t.label, t.buttons = 0, 0, nil
			t.items, t.statusText = nil, ""
			if t.font != 0 {
				pDeleteObject.Call(t.font)
				t.font = 0
			}
			return 0
		}
	}
	if hwnd == t.hwnd && uint32(m) == t.taskbar && t.taskbar != 0 {
		// Explorer restarted or the DPI changed: the icon is gone.
		t.added.Store(false)
		t.restartIcon()
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, m, wp, lp)
	return r
}

func (t *Tray) menu() {
	t.mu.Lock()
	v := t.view
	t.mu.Unlock()
	h, _, _ := pCreatePopupMenu.Call()
	if h == 0 {
		t.emergency()
		return
	}
	defer pDestroyMenu.Call(h)
	if !appendItems(h, MenuItems(v)) {
		t.emergency()
		return
	}
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	pSetForegroundWindow.Call(t.hwnd)
	cmd, _, _ := pTrackPopupMenu.Call(h, tpmReturnCmd|tpmRightButton|tpmNoNotify, uintptr(p.X), uintptr(p.Y), 0, t.hwnd, 0)
	pPostMessageW.Call(t.hwnd, wmNull, 0, 0)
	if cmd != 0 {
		t.do(int(cmd), v)
	}
}

// appendItems fills a menu. A submenu goes with the menu it hangs on.
func appendItems(menu uintptr, items []Item) bool {
	for _, it := range items {
		if it.ID == 0 && it.Sub == nil {
			pAppendMenuW.Call(menu, mfSeparator, 0, 0)
			continue
		}
		flags, id := uintptr(mfString), uintptr(it.ID)
		if !it.Enabled {
			flags |= mfGrayed
		}
		if it.Sub != nil {
			sub, _, _ := pCreatePopupMenu.Call()
			if sub == 0 || !appendItems(sub, it.Sub) {
				pDestroyMenu.Call(sub)
				return false
			}
			flags, id = flags|mfPopup, sub
		}
		if ok, _, _ := pAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(u16(it.Text)))); ok == 0 {
			return false
		}
	}
	return true
}

// do runs a command; callbacks run on goroutines so the thread stays free.
func (t *Tray) do(id int, v View) {
	switch id {
	case CmdStatus:
		t.openStatus()
		return
	case CmdClose:
		t.dismissStatus()
		return
	case CmdKill:
		if !v.UIStuck || v.UIKillID == 0 || winutil.MessageBox("OhMyTai", askKill.In(v.Language), winutil.MBYesNo|winutil.MBIconWarning|winutil.MBTopmost|windows.MB_DEFBUTTON2) != winutil.IDYes {
			return
		}
	case CmdExit:
		if winutil.MessageBox("OhMyTai", askQuit.In(v.Language), winutil.MBYesNo|winutil.MBIconWarning|winutil.MBTopmost|windows.MB_DEFBUTTON2) != winutil.IDYes {
			return
		}
	}
	go t.cb.control(id, v)
}

func (t *Tray) dismissStatus() {
	if t.status == 0 {
		return
	}
	if t.snapshot().KeepStatus {
		pShowWindow.Call(t.status, swMinimize)
	} else {
		pDestroyWindow.Call(t.status)
	}
}

// If the window class, thread, menu or controls failed, retain a native
// two-step exit and offer pause without going through the web page.
func (t *Tray) emergency() {
	if !t.fallback.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer t.fallback.Store(false)
		v := t.snapshot()
		ask := func(text string) bool {
			return winutil.MessageBox(statusTitle.In(v.Language), text, winutil.MBYesNo|winutil.MBIconWarning|winutil.MBTopmost|windows.MB_DEFBUTTON2) == winutil.IDYes
		}
		if v.Phase == "stopping" {
			winutil.MessageBox(statusTitle.In(v.Language), StatusText(v), winutil.MBOK|winutil.MBTopmost)
			return
		}
		text := StatusText(v) + "\r\n\r\n" + askFallback.In(v.Language)
		if v.Phase == "recording" {
			text += askOrPause.In(v.Language)
		}
		if ask(text) {
			t.do(CmdExit, v)
		} else if v.Phase == "recording" && ask(askPause.In(v.Language)) {
			t.cb.control(CmdPause, v)
		}
	}()
}

func windowDPI(hwnd uintptr) uintptr {
	if pGetDpiForWindow.Find() == nil {
		if d, _, _ := pGetDpiForWindow.Call(hwnd); d != 0 {
			return d
		}
	}
	return 96
}

// openStatus creates (or brings up) the native status window.
func (t *Tray) openStatus() {
	if t.status != 0 {
		pShowWindow.Call(t.status, swRestore)
		pSetForegroundWindow.Call(t.status)
		t.refreshStatus()
		return
	}
	inst, _, _ := pGetModuleHandleW.Call(0)
	dpi := windowDPI(t.hwnd)
	t.title = statusTitle.In(t.snapshot().Language)
	t.status, _, _ = pCreateWindowExW.Call(wsExTopmost|wsExDlgModalFrame, uintptr(unsafe.Pointer(u16("OhMyTai.Status"))), uintptr(unsafe.Pointer(u16(t.title))),
		wsOverlapped|wsCaption|wsSysMenu|wsMinimizeBox, 80*dpi/96, 64*dpi/96, 480*dpi/96, 355*dpi/96, 0, 0, inst, 0)
	if t.status == 0 {
		t.emergency()
		return
	}
	t.resizeStatus(windowDPI(t.status))
	if t.status != 0 {
		pShowWindow.Call(t.status, swShow)
		pSetForegroundWindow.Call(t.status)
	}
}

// A scrollable read-only text control keeps accumulated warnings reachable
// even at high DPI. Do not recreate buttons for each new activity second.
func (t *Tray) resizeStatus(dpi uintptr) {
	if dpi == 0 || t.status == 0 {
		return
	}
	t.dpi = dpi
	s := func(v int) uintptr { return uintptr(v) * dpi / 96 }
	pSetWindowPos.Call(t.status, 0, 0, 0, s(480), s(355), swpNoMove|swpNoZOrder|swpNoActivate)
	if t.label != 0 {
		pDestroyWindow.Call(t.label)
	}
	t.statusText, t.items = "", nil
	inst, _, _ := pGetModuleHandleW.Call(0)
	t.label, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(u16("EDIT"))), 0, wsChild|wsVisible|wsTabStop|wsVScroll|esMultiLine|esReadOnly, s(16), s(14), s(430), s(200), t.status, 0, inst, 0)
	if t.label == 0 {
		t.statusFailure()
		return
	}
	old := t.font
	t.font, _, _ = pCreateFontW.Call(uintptr(-int(s(14))), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16("Microsoft YaHei UI"))))
	pSendMessageW.Call(t.label, wmSetFont, t.font, 1)
	t.refreshStatus()
	if old != 0 {
		pDeleteObject.Call(old)
	}
}

func (t *Tray) statusFailure() {
	t.log("status_controls_failed")
	pDestroyWindow.Call(t.status)
	t.emergency()
}

func (t *Tray) layoutButtons(v View) {
	items := StatusButtons(v, t.added.Load())
	same := func(a, b Item) bool { return a.ID == b.ID && a.Text == b.Text && a.Enabled == b.Enabled }
	if slices.EqualFunc(t.items, items, same) && t.shown.CaptureRev == v.CaptureRev && t.shown.UIKillID == v.UIKillID && (!retryable(v) || t.shown.StatusRev == v.StatusRev) {
		return
	}
	for b := range t.buttons {
		pDestroyWindow.Call(b)
	}
	t.buttons = map[uintptr]int{}
	t.shown, t.items = v, items
	inst, _, _ := pGetModuleHandleW.Call(0)
	s := func(v int) uintptr { return uintptr(v) * t.dpi / 96 }
	places := PlaceButtons(items)
	pSetWindowPos.Call(t.status, 0, 0, 0, s(480), s(StatusHeight(places)), swpNoMove|swpNoZOrder|swpNoActivate)
	for i, it := range items {
		at := places[i]
		style := uintptr(wsChild | wsVisible | wsTabStop | bsPushButton)
		if !it.Enabled {
			style |= wsDisabled
		}
		b, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(u16("BUTTON"))), uintptr(unsafe.Pointer(u16(it.Text))),
			style, s(at.X), s(at.Y), s(at.W), s(30), t.status, uintptr(it.ID), inst, 0)
		if b == 0 {
			t.statusFailure()
			return
		}
		pSendMessageW.Call(b, wmSetFont, t.font, 1)
		if it.Enabled {
			t.buttons[b] = it.ID
		} else {
			t.buttons[b] = 0
		}
	}
}

func (t *Tray) refreshStatus() {
	if t.status == 0 || t.label == 0 {
		return
	}
	v := t.snapshot()
	if title := statusTitle.In(v.Language); title != t.title {
		t.title = title
		pSetWindowTextW.Call(t.status, uintptr(unsafe.Pointer(u16(title))))
	}
	text := StatusText(v)
	if t.statusText != text {
		if ok, _, _ := pSetWindowTextW.Call(t.label, uintptr(unsafe.Pointer(u16(text)))); ok == 0 {
			t.statusFailure()
			return
		}
		t.statusText = text
	}
	t.layoutButtons(v)
}

func (t *Tray) post(msg uintptr) bool {
	select {
	case <-t.ready:
	default:
		return false
	}
	select {
	case <-t.done:
		return false
	default:
	}
	if t.hwnd == 0 {
		return false
	}
	ok, _, _ := pPostMessageW.Call(t.hwnd, msg, 0, 0)
	return ok != 0
}

// Update replaces the view and refreshes tooltip and status window.
func (t *Tray) Update(v View) {
	t.mu.Lock()
	t.view = v
	t.mu.Unlock()
	t.post(msgUpdate)
}

// ShowStatus opens the native status window on the tray thread.
func (t *Tray) ShowStatus() {
	if !t.post(msgStatus) {
		t.emergency()
	}
}

// Balloon shows a notification (best effort). Without an icon yet, the latest
// one waits until the icon is added.
func (t *Tray) Balloon(title, text string) {
	t.mu.Lock()
	t.balloon, t.quiet, t.unsaid = [2]string{title, text}, false, true
	t.mu.Unlock()
	t.post(msgBalloon)
}

// Remind shows a notification without sound, which Windows keeps to itself
// during quiet time. One that warns and still waits goes first.
func (t *Tray) Remind(title, text string) {
	t.mu.Lock()
	if !t.unsaid {
		t.balloon, t.quiet, t.unsaid = [2]string{title, text}, true, true
	}
	t.mu.Unlock()
	t.post(msgBalloon)
}

// Available reports whether the icon is currently shown.
func (t *Tray) Available() bool {
	return t.added.Load()
}

// Close removes the icon and ends the thread.
func (t *Tray) Close() {
	t.post(msgQuit)
	select {
	case <-t.done:
	case <-time.After(2 * time.Second):
	}
}
