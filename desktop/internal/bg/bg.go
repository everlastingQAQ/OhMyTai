// Package bg is the background mode's composition root (01-design §4.2):
// time zone provider, both pipes, tray, ui ownership, data directory, lock,
// settings, the supervisor and the host API. It never imports Wails and
// never starts WebView2; the window is a separate --ui process.
package bg

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/hostapi"
	"ohmytai/desktop/internal/instance"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/rest"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/tray"
	"ohmytai/desktop/internal/uiproc"
	"ohmytai/desktop/internal/webview2"
	"ohmytai/desktop/internal/winutil"
	"ohmytai/desktop/internal/zone"
)

// Options configure one background run. The zero value of every override
// means the real Windows implementation.
type Options struct {
	Build    string
	FromUser bool   // started by a double click: open the window once (step 15)
	Settled  string // "first" or "update" when launched after settling into home

	// Test and tooling overrides.
	Inspect           appid.Inspect
	ReadArtwork       appid.Reader
	Layout            *paths.Layout
	Zone              *zone.Provider
	Start             func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error)
	Listen            func(kind string) (ipc.Listener, error)
	Verify            func(ipc.Conn) bool
	Spawn             func() (uiproc.Proc, error)
	WebView2          func() bool
	Ready             func(*Host)  // called once everything is wired
	Warn              func(string) // synthetic substitute for the native exit warning
	Timings           supervisor.Timings
	Rest              func(idle bool) // instead of rest.Release, and how long nothing happens before it
	RestAfter         time.Duration
	IdleRestInterval  time.Duration         // default rest.DefaultIdleInterval (20m)
	IdleRestThreshold uint64                // default rest.DefaultIdleThreshold (15 MiB)
	WorkingSet        func() (uint64, bool) // default rest.PrivateWorkingSet
}

// Host is the running background, exposed for tests.
type Host struct {
	Sup  *supervisor.Supervisor
	API  *hostapi.API
	UI   *uiproc.Manager
	Tray *tray.Tray
	Zone *zone.Provider

	log                    *logger
	uiDown, activationDown atomic.Bool
	refresh                func()
}

// Run executes the background and returns the process exit code.
func Run(o Options) int {
	sid, err := winutil.UserSID()
	if err != nil {
		return 1
	}
	session, err := winutil.SessionID()
	if err != nil || session == 0 {
		return 1
	}
	image, err := winutil.ImagePath()
	if err != nil || image == "" {
		return 1
	}

	layout := paths.Layout{}
	if o.Layout != nil {
		layout = *o.Layout
	} else if layout, err = paths.Default(); err != nil {
		winutil.MessageBox("OhMyTai", "找不到本地应用数据目录，OhMyTai 无法启动。", winutil.MBOK|winutil.MBIconError)
		return 1
	}
	h := &Host{}
	logName := fmt.Sprintf("background-%d.log", session)
	var unpin func()
	pin := func(next func()) {
		if unpin != nil {
			unpin()
		}
		unpin = next
	}
	defer func() {
		if unpin != nil {
			unpin()
		}
	}()
	h.log = &logger{}
	defer h.log.close()
	logf := h.log.printf

	// step 3: zone provider before pipes
	z := o.Zone
	if z == nil {
		z = zone.New(zone.System)
	}
	h.Zone = z

	var sup *supervisor.Supervisor
	var api *hostapi.API
	var tr *tray.Tray
	var mgr *uiproc.Manager
	var uiMu sync.Mutex
	var currentUI uiproc.Snapshot
	var tidy *rest.Later
	var storeGen atomic.Uint64

	wvState := func() string {
		if o.WebView2 != nil {
			return (webview2.Result{OK: o.WebView2()}).Status()
		}
		return webview2.System().Status()
	}

	var fallbackShown bool
	refresh := func() {
		// Called even from Stop: never wait on process management or I/O.
		uiMu.Lock()
		defer uiMu.Unlock()
		st := sup.Status()
		v := viewOf(st, currentUI)
		v.UIDown = h.uiDown.Load()
		// If the activation pipe is down too, double clicking cannot
		// restore the native controls. Keep them on the taskbar.
		v.KeepStatus = h.activationDown.Load() && (st.Tray == "retrying" || st.Tray == "unavailable")
		tr.Update(v)
		if v.KeepStatus && !fallbackShown && st.Phase != supervisor.Stopping {
			tr.ShowStatus()
		}
		fallbackShown = v.KeepStatus
	}
	h.refresh = refresh

	var iconHelper *appid.IconHelperClient
	readArtwork := o.ReadArtwork
	var readArtworkStatus func(appid.Identity, appid.Locator) (appid.Artwork, bool)
	if readArtwork == nil {
		iconHelper = appid.NewIconHelperClient(image)
		readArtwork = iconHelper.Read
		readArtworkStatus = iconHelper.ReadWithStatus
		defer iconHelper.Close()
	}

	setAuto, readAuto := autostartHooks(image)
	d := supervisor.Deps{
		DBPath:   layout.DB,
		IconsDir: layout.Icons,
		UserSID:  sid,
		EnsureDir: func() error {
			done, err := paths.HoldRoot(layout, sid)
			if err != nil {
				return err
			}
			pin(done)
			return nil
		},
		Lock: func() (func() error, error) {
			rel, err := instance.Lock(layout.Lock)
			if errors.Is(err, instance.ErrLocked) {
				return nil, supervisor.ErrLocked
			}
			if err != nil {
				return nil, err
			}
			return func() error {
				h.log.close()
				return rel()
			}, nil
		},
		CheckStorage: func() error {
			done, err := paths.HoldData(layout, sid)
			if err == nil {
				pin(done)
				err = paths.VerifyData(layout, sid, logName)
			}
			if err != nil {
				h.log.close()
				return err
			}
			return h.log.enable(filepath.Join(layout.Logs, logName), sid)
		},
		Settings:          &settings.Store{Path: layout.Settings, Categories: layout.Categories},
		State:             settings.State{Dir: layout.State},
		Open:              activity.Open,
		Start:             o.Start,
		Inspect:           o.Inspect,
		ReadArtwork:       readArtwork,
		ReadArtworkStatus: readArtworkStatus,
		OnIconPrefetch: func() {
			if tidy != nil {
				tidy.Soon()
			}
		},
		Zone:          z,
		Autostart:     setAuto,
		ReadAutostart: readAuto,
		OnStatus: func(st supervisor.Status) {
			api.OnStatus(st)
			refresh()
			// The Store before this one has left memory behind.
			if storeGen.Swap(st.StoreGen) != st.StoreGen {
				tidy.Soon()
			}
		},
		OnChange: func(c collector.Change, g uint64) {
			api.OnChange(c, g)
		},
		Logf:    logf,
		Settled: o.Settled,
		T:       o.Timings,
	}
	if d.Start == nil {
		d.Start = collector.Start
	}
	sup = supervisor.New(d)
	h.Sup = sup

	// step 6 (before pipes accept): an orphan window from a previous background
	adopt := instance.Exists(instance.UIName(sid))
	spawn := o.Spawn
	if spawn == nil {
		spawn = uiproc.SpawnUI(image)
	}
	mgr = uiproc.New(uiproc.Deps{
		Spawn:         spawn,
		Open:          uiproc.OpenPID,
		MutexExists:   func() bool { return instance.Exists(instance.UIName(sid)) },
		WebView2State: wvState,
		UIDown:        h.uiDown.Load,
		AllowFG:       winutil.AllowForeground,
		Focus:         func() { api.Focus() },
		Native:        func() { refresh(); tr.ShowStatus() },
		TrayDown: func() bool {
			state := sup.Status().Tray
			return state == "unavailable" || state == "retrying" || (state == "starting" && !tr.Available())
		},
		OnChange: func(s uiproc.Snapshot) {
			uiMu.Lock()
			currentUI = s
			uiMu.Unlock()
			sup.SetAux(func(x *supervisor.Status) { x.UI.WebView2 = s.WebView2 })
			refresh()
		},
		Logf: logf,
	}, adopt)
	h.UI = mgr
	currentUI = mgr.Snapshot()
	api = hostapi.New(sup, z, mgr)
	h.API = api
	release, after := o.Rest, o.RestAfter
	if release == nil {
		release, after = rest.Release, 4*time.Second
	}
	tidy = rest.New(after, func() { release(api.Windows() == 0) })
	api.Burst = tidy.Soon
	z.OnChange(func(uint64) {
		api.OnZone()
	})

	// step 4: both pipes, first instance only
	listen := o.Listen
	verify := o.Verify
	if listen == nil {
		listen = func(kind string) (ipc.Listener, error) { return listenPipe(sid, session, kind) }
		verify = verifyPeer(session, image)
	}
	epoch := randomHex()
	var listeners []ipc.Listener
	var servers []*ipc.Server
	ipcState := "ok"
	for _, kind := range []string{ipc.PipeUI, ipc.PipeCtl} {
		l, err := listen(kind)
		if err != nil {
			h.pipeDown(kind)
			ipcState = "squatted"
			if !errors.Is(err, ipc.ErrSquatted) {
				ipcState = "failed"
			}
			continue
		}
		listeners = append(listeners, l)
		srv := &ipc.Server{Kind: kind, Build: o.Build, Epoch: epoch, Caps: hostapi.Caps, Handler: api, Verify: verify}
		if kind == ipc.PipeUI {
			srv.Limits = ipc.UILimits()
			srv.Admit, srv.Attach, srv.Detach = api.Admit, api.Attach, api.Detach
		} else {
			srv.Limits = ipc.CtlLimits()
		}
		servers = append(servers, srv)
	}

	// Construct the entire graph before starting callbacks or accepting peers.
	tr = tray.New(tray.Callbacks{
		Show: func() { h.show() },
		Pause: func(rev uint64) {
			if _, e := sup.SetPaused(true, rev); e != nil {
				logf("tray_pause code=%s", e.Code)
				if e.Code == ipc.CodeConflict {
					tr.Balloon("OhMyTai", "记录状态已变化，请核对后重新操作。")
				}
			}
			refresh()
		},
		Resume: func(rev uint64) {
			if _, e := sup.SetPaused(false, rev); e != nil {
				logf("tray_resume code=%s", e.Code)
				if e.Code == ipc.CodeConflict {
					tr.Balloon("OhMyTai", "记录状态已变化，请核对后重新操作。")
				}
				if e.Code == ipc.CodeStorage {
					tr.Balloon("OhMyTai", "无法保存设置，记录仍保持暂停。")
				}
			}
			refresh()
		},
		Retry: func(rev uint64) {
			if _, e := sup.Retry(rev); e != nil {
				logf("tray_retry_phase code=%s", e.Code)
				if e.Code == ipc.CodeConflict {
					tr.Balloon("OhMyTai", "状态已变化，请核对后重新操作。")
				}
			}
		},
		Exit:         func() { sup.Stop(); mgr.Stop() },
		Logf:         logf,
		KillUI:       mgr.Kill,
		OpenDownload: func() { winutil.OpenURL(webview2.DownloadURL) },
		ZoneCheck: func() {
			if z.Check() {
				logf("zone changed")
			}
		},
		TrayState: func(s string) { sup.SetAux(func(x *supervisor.Status) { x.Tray = s }) },
		EndSession: func(deadline time.Time) {
			sup.EndSession(time.Until(deadline))
			mgr.Stop()
		},
	})
	h.Tray = tr
	tr.Start()
	mgr.Start()
	sup.SetAux(func(s *supervisor.Status) { s.IPC = ipcState })
	refresh()
	for i, srv := range servers {
		go h.serve(srv, listeners[i])
	}
	// Probe outside the supervision and tray loops, so a slow registry or
	// volume cannot delay starting the stop sequence.
	go func() {
		state := wvState()
		sup.SetAux(func(s *supervisor.Status) {
			if s.Phase != supervisor.Stopping && s.UI.WebView2 == "unknown" {
				s.UI.WebView2 = state
			}
		})
	}()

	go renewZone(sup.StopBegan(), time.Hour, api.OnZone)
	go h.checkWindows(5*time.Second, time.Minute)
	if iconHelper != nil {
		go func() {
			<-sup.StopBegan()
			iconHelper.Close()
		}()
	}
	idleInterval := o.IdleRestInterval
	if idleInterval == 0 {
		idleInterval = rest.DefaultIdleInterval
	}
	idleThreshold := o.IdleRestThreshold
	if idleThreshold == 0 {
		idleThreshold = rest.DefaultIdleThreshold
	}
	measureWS := o.WorkingSet
	if measureWS == nil {
		measureWS = rest.PrivateWorkingSet
	}
	idleDone := make(chan struct{})
	go func() {
		defer close(idleDone)
		rest.IdleTrim(sup.StopBegan(), idleInterval, idleThreshold, func() bool { return api.Windows() == 0 }, measureWS, release)
	}()

	// step 15 and notices: open the window once the start-up phase is known.
	go h.afterStart(o.FromUser)
	tidy.Soon() // for what starting leaves behind
	if o.Ready != nil {
		o.Ready(h)
	}

	res := sup.Run()
	tidy.Stop()
	<-idleDone
	mgr.Stop()
	if !res.SystemEnd {
		api.WaitForUIExit(250 * time.Millisecond)
	}
	for _, l := range listeners {
		_ = l.Close()
	}
	if !res.SystemEnd && (res.Code == 10 || res.Code == 12) {
		w := sup.Status().Write
		text := exitNotice(res.Reason, w.Lost, w.Unconfirmed)
		if o.Warn != nil {
			o.Warn(text)
		} else {
			winutil.MessageBox("OhMyTai", text, winutil.MBOK|winutil.MBIconWarning|winutil.MBTopmost)
		}
	}
	tr.Close()
	return res.Code
}

func (h *Host) pipeDown(kind string) {
	if kind == ipc.PipeUI {
		h.uiDown.Store(true)
	} else {
		h.activationDown.Store(true)
	}
}

func (h *Host) serve(srv *ipc.Server, l ipc.Listener) {
	_ = srv.Serve(l)
	select {
	case <-h.Sup.StopBegan():
		return
	default:
		h.pipeDown(srv.Kind)
		h.Sup.SetAux(func(s *supervisor.Status) { s.IPC = "failed" })
		h.refresh() // the other listener may already have published "failed"
		h.Tray.Balloon("OhMyTai", "本机通信中断。请从托盘或状态窗口退出后重新启动。")
		h.log.printf("pipe_stopped kind=%s", srv.Kind)
	}
}

// Renew the finite table even when the rules and zoneRev did not change.
func renewZone(stop <-chan struct{}, interval time.Duration, publish func()) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			publish()
		}
	}
}

func (h *Host) show() {
	if h.Sup.Status().Phase == supervisor.Stopping {
		return
	}
	h.UI.Open()
}

// checkWindows leaves evidence in the log that no window of the program
// holds up the desktop, once while everything starts and once at rest.
func (h *Host) checkWindows(waits ...time.Duration) {
	for _, wait := range waits {
		select {
		case <-h.Sup.StopBegan():
			return
		case <-time.After(wait):
			if found := winutil.Windows(h.UI.PID()); found != "" {
				h.log.printf("windows ms: %s", found)
			}
		}
	}
}

// afterStart waits for the first phase after starting. If the user started
// the program directly it opens the window (§4.2 step 15), which also tells
// about an unproven last exit. Otherwise a notification does, once.
func (h *Host) afterStart(fromUser bool) {
	for i := 0; i < 600; i++ {
		st := h.Sup.Status()
		if st.Phase != supervisor.Starting && st.Phase != supervisor.Opening {
			if fromUser && st.Phase != supervisor.Stopping {
				h.UI.Show()
			} else if notice := startupNotice(st); notice != "" {
				h.Tray.Balloon("OhMyTai", notice)
			}
			return
		}
		select {
		case <-h.Sup.StopBegan():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	if fromUser {
		h.UI.Show() // still opening after a minute: show the status anyway
	}
}

func recoveryNotice(st supervisor.Status) string {
	var notice string
	if st.LastExit != nil && *st.LastExit != "ok" {
		notice = "上次" + exitNotice(*st.LastExit, st.LastLost, st.LastUnconfirmed)
	}
	if st.Settings == "reset" {
		notice += "设置文件已损坏，已保留原件，需重新同意。"
	}
	return notice
}

func startupNotice(st supervisor.Status) string {
	notice := recoveryNotice(st)
	if st.Unclean && notice == "" {
		notice = "上次没能确认正常结束。"
	}
	if st.Unclean && st.Consent && st.Paused {
		notice += "现在先暂停着，确认没问题就可以恢复记录。"
	}
	return notice
}

func exitNotice(reason string, lost, unknown int) string {
	text := "退出没有做完。"
	switch reason {
	case "source_failed":
		text = "运行时记录中断过，可能少记了一会儿。"
	case "close_failed":
		text = "没能确认数据库已经关好。数据文件请先留着别动。"
	case "write_failed":
		text = "运行时写入出错。数据文件请先留着别动。"
	}
	if lost > 0 {
		text += fmt.Sprintf("已确认丢失 %d 秒。", lost)
	}
	if unknown > 0 {
		text += fmt.Sprintf("有 %d 秒尚未确认是否保存。", unknown)
	}
	return text
}

// viewOf maps status and window ownership to the tray view.
func viewOf(st supervisor.Status, ui uiproc.Snapshot) tray.View {
	writeLive := st.Write.Delayed || st.Write.Full || st.Write.State == "full" || st.Write.Near || st.Write.State == "failed" || st.Write.State == "verifying" || st.Write.Class == "full"
	newLoss := st.Write.Lost > st.SeenLost || st.Write.Unconfirmed > st.SeenUnconfirmed
	lost, unconfirmed := 0, 0
	if newLoss || writeLive {
		lost, unconfirmed = st.Write.Lost, st.Write.Unconfirmed
	}
	v := tray.View{Phase: st.Phase, Code: st.Code, Paused: st.Paused, Consent: st.Consent, Unclean: st.Unclean,
		StatusRev: st.StatusRev, CaptureRev: st.CaptureRev, IPCFailed: st.IPC != "ok", ReadStalled: st.Read != "ok",
		WriteBad: newLoss || writeLive, SettingsBad: st.Settings == "unsaved",
		RecoveryNotice: recoveryNotice(st), WriteNear: st.Write.Near,
		WriteState: st.Write.State, WriteClass: st.Write.Class, WriteFull: st.Write.Full || st.Write.State == "full", WriteDelayed: st.Write.Delayed, AutoMismatch: st.AutostartState != "", Lost: lost, Unconfirmed: unconfirmed,
		UI: ui.State, UIStuck: ui.Stuck, UIKillID: ui.KillID, WebView2OK: st.UI.WebView2 != "missing" && st.UI.WebView2 != "failed",
		WebView2Failed: st.UI.WebView2 == "failed"}
	if st.Stop != nil {
		v.Stop = *st.Stop
	}
	return v
}

func randomHex() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Logging is opt-in after verification under the exclusive lock. Neither
// early callbacks, standby nor late callbacks may open a file on demand.
type logger struct {
	mu sync.Mutex
	f  *os.File
}

func (l *logger) enable(path, user string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		return nil
	}
	f, err := paths.OpenLog(path, user)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	if fi.Size() > 1<<20 {
		if err = f.Close(); err != nil {
			return err
		}
		if err = os.Rename(path, path+".1"); err != nil {
			return err
		}
		f, err = paths.OpenLog(path, user)
		if err != nil {
			return err
		}
	}
	l.f = f
	fmt.Fprintf(l.f, "%s start\n", time.Now().UTC().Format(time.RFC3339))
	return nil
}

func (l *logger) printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return
	}
	fmt.Fprintf(l.f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
}

func (l *logger) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}
}
