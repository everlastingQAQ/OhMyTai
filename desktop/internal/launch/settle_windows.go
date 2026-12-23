//go:build windows

package launch

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"ohmytai/desktop/internal/instance"
	"ohmytai/desktop/internal/winutil"
)

const (
	wmQueryEndSession  = 0x11
	wmEndSession       = 0x16
	wmClose            = 0x10
	endSessionCloseApp = 1
	smtoAbortIfHung    = 2
	trayClass          = "OhMyTai.Tray"
)

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	procFindWindowEx       = user32.NewProc("FindWindowExW")
	procPostMessage        = user32.NewProc("PostMessageW")
	procSendMessageTimeout = user32.NewProc("SendMessageTimeoutW")
	clsidShellLink         = guid("{00021401-0000-0000-C000-000000000046}")
	iidShellLinkW          = guid("{000214F9-0000-0000-C000-000000000046}")
	iidPersistFile         = guid("{0000010B-0000-0000-C000-000000000046}")
)

func guid(value string) windows.GUID { id, _ := windows.GUIDFromString(value); return id }

func homePath() string {
	base, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, windows.KF_FLAG_DEFAULT)
	if err != nil || !filepath.IsAbs(base) || strings.HasPrefix(base, `\\`) {
		return ""
	}
	return filepath.Join(base, "Programs", "OhMyTai", "OhMyTai.exe")
}

// CleanHome removes leftover .old / .new files next to home (best effort).
func CleanHome() { cleanHomeFiles(homePath()) }

// Settle moves a double-clicked build into %LOCALAPPDATA%\Programs\OhMyTai\OhMyTai.exe.
func Settle() (bool, int) {
	sid, err := winutil.UserSID()
	if err != nil {
		return false, 0
	}
	session, err := winutil.SessionID()
	if err != nil || session == 0 {
		return false, 0
	}
	self, err := winutil.ImagePath()
	if err != nil || self == "" {
		return false, 0
	}
	home := homePath()
	if home == "" {
		return false, 0
	}
	return settle(settleDeps{
		Self:     self,
		Home:     home,
		SamePath: winutil.SamePath,
		SameFile: os.SameFile,
		Lock: func() (func(), bool, error) {
			m, owned, err := instance.Create(instance.SetupName(sid))
			if err != nil || !owned {
				return nil, owned, err
			}
			return m.Release, true, nil
		},
		Version: fileVersion,
		AskDowngrade: func() bool {
			return winutil.MessageBox("OhMyTai", "电脑上的 OhMyTai 比这个新。\n要换回这个旧版本吗？",
				winutil.MBYesNo|winutil.MBIconWarning|winutil.MBDefButton2) == winutil.IDYes
		},
		Running: func() bool {
			return instance.Exists(instance.BgName(sid)) || instance.Exists(instance.UIName(sid))
		},
		BgOtherPath: func(home string) bool {
			if !instance.Exists(instance.BgName(sid)) {
				return false
			}
			return len(findTrayWindows(session, home, false)) > 0
		},
		EndRunning: func(allowSameHome bool) bool {
			return endRunning(sid, session, home, allowSameHome)
		},
		WarnNotEnded: func() {
			winutil.MessageBox("OhMyTai", "旧版本还没退出，没法换成新版。\n从托盘退出 OhMyTai，再打开一次这个新版。",
				winutil.MBOK|winutil.MBIconWarning)
		},
		Replace:  replaceExe,
		ReadRun:  winutil.ReadAutostart,
		WriteRun: winutil.WriteAutostart,
		Shortcut: createShortcut,
		Start:    startHome,
		AllowFG:  winutil.AllowForeground,
		Clean:    cleanHomeFiles,
	})
}

// fileVersion reads the four numbers mkres writes from the commit's time.
func fileVersion(path string) (uint64, bool) {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return 0, false
	}
	data := make([]byte, size)
	if windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&data[0])) != nil {
		return 0, false
	}
	var info *windows.VS_FIXEDFILEINFO
	var n uint32
	if windows.VerQueryValue(unsafe.Pointer(&data[0]), `\`, unsafe.Pointer(&info), &n) != nil || uintptr(n) < unsafe.Sizeof(*info) || info.Signature != 0xFEEF04BD {
		return 0, false
	}
	return uint64(info.FileVersionMS)<<32 | uint64(info.FileVersionLS), true
}

type trayTarget struct {
	hwnd uintptr
	pid  uint32
}

func findTrayWindows(session uint32, home string, allowSameHome bool) []trayTarget {
	class, _ := windows.UTF16PtrFromString(trayClass)
	var out []trayTarget
	for hwnd, _, _ := procFindWindowEx.Call(0, 0, uintptr(unsafe.Pointer(class)), 0); hwnd != 0; hwnd, _, _ = procFindWindowEx.Call(0, hwnd, uintptr(unsafe.Pointer(class)), 0) {
		if pid := ownedByOther(windows.HWND(hwnd), session, home, allowSameHome); pid != 0 {
			out = append(out, trayTarget{hwnd: hwnd, pid: pid})
		}
	}
	return out
}

func endRunning(sid string, session uint32, home string, allowSameHome bool) bool {
	bgName, uiName := instance.BgName(sid), instance.UIName(sid)
	var procs []windows.Handle
	defer func() {
		for _, h := range procs {
			windows.CloseHandle(h)
		}
	}()
	for _, t := range findTrayWindows(session, home, allowSameHome) {
		// Open before signalling so we can wait even if the process exits immediately.
		h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, t.pid)
		var res uintptr
		ok, _, _ := procSendMessageTimeout.Call(t.hwnd, wmQueryEndSession, 0, endSessionCloseApp, smtoAbortIfHung, 10000, uintptr(unsafe.Pointer(&res)))
		if ok != 0 && res != 0 {
			procSendMessageTimeout.Call(t.hwnd, wmEndSession, 1, endSessionCloseApp, smtoAbortIfHung, 10000, uintptr(unsafe.Pointer(&res)))
			if err == nil {
				procs = append(procs, h)
			}
		} else if err == nil {
			windows.CloseHandle(h)
		}
	}
	deadline := time.Now().Add(20 * time.Second)
	if len(procs) == 0 && instance.Exists(bgName) {
		deadline = time.Now().Add(2 * time.Second)
	}
	for _, h := range procs {
		wait := time.Until(deadline)
		if wait <= 0 {
			return false
		}
		r, err := windows.WaitForSingleObject(h, uint32(wait.Milliseconds()))
		if err != nil || r != windows.WAIT_OBJECT_0 {
			return false
		}
	}
	if !waitMutexGone(bgName, time.Until(deadline)) {
		return false
	}
	// The window goes with its background. One that missed the message still
	// stands there now, and is closed the way its X would do it. Hidden
	// windows of WebView2 and COM are left alone.
	if waitMutexGone(uiName, time.Second) {
		return true
	}
	_ = windows.EnumWindows(windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		if windows.IsWindowVisible(hwnd) && ownedByOther(hwnd, session, home, allowSameHome) != 0 {
			procPostMessage.Call(uintptr(hwnd), wmClose, 0, 0)
		}
		return 1
	}), nil)
	return waitMutexGone(uiName, 9*time.Second)
}

func waitMutexGone(name string, d time.Duration) bool {
	end := time.Now().Add(d)
	for {
		if !instance.Exists(name) {
			return true
		}
		if !time.Now().Before(end) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// ownedByOther returns the process of a window of another OhMyTai.exe in this
// session, or 0. With allowSameHome it may also be the one at home.
func ownedByOther(hwnd windows.HWND, session uint32, home string, allowSameHome bool) uint32 {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid == 0 || pid == windows.GetCurrentProcessId() {
		return 0
	}
	if s, err := winutil.ProcessSession(pid); err != nil || s != session {
		return 0
	}
	img, err := winutil.ProcessImage(pid)
	if err != nil || !strings.EqualFold(filepath.Base(img), "OhMyTai.exe") || (!allowSameHome && winutil.SamePath(img, home)) {
		return 0
	}
	return pid
}

func replaceExe(newPath, homePath string) error {
	return replaceWithRetry(newPath, homePath, func(src, dst string, writeThrough bool) error {
		sp, err := windows.UTF16PtrFromString(src)
		if err != nil {
			return err
		}
		dp, err := windows.UTF16PtrFromString(dst)
		if err != nil {
			return err
		}
		var flags uint32 = windows.MOVEFILE_REPLACE_EXISTING
		if writeThrough {
			flags |= windows.MOVEFILE_WRITE_THROUGH
		}
		return windows.MoveFileEx(sp, dp, flags)
	}, time.Sleep, time.Now)
}

type comObject struct{ vtable *[24]uintptr }

//go:uintptrescapes
func (o *comObject) call(slot int, args ...uintptr) bool {
	if o == nil {
		return false
	}
	argv := make([]uintptr, len(args)+1)
	argv[0] = uintptr(unsafe.Pointer(o))
	copy(argv[1:], args)
	hr, _, _ := syscall.SyscallN(o.vtable[slot], argv...)
	return int32(hr) >= 0
}

func (o *comObject) release() {
	if o != nil {
		o.call(2)
	}
}

func (o *comObject) query(id *windows.GUID) *comObject {
	var out *comObject
	if !o.call(0, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&out))) {
		return nil
	}
	return out
}

func createShortcut(home string) error {
	programs, err := windows.KnownFolderPath(windows.FOLDERID_Programs, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return err
	}
	linkPath := filepath.Join(programs, "OhMyTai.lnk")
	workDir := filepath.Dir(home)
	descP, err := windows.UTF16PtrFromString("OhMyTai")
	if err != nil {
		return err
	}
	dirP, err := windows.UTF16PtrFromString(workDir)
	if err != nil {
		return err
	}
	homeP, err := windows.UTF16PtrFromString(home)
	if err != nil {
		return err
	}
	linkP, err := windows.UTF16PtrFromString(linkPath)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err != nil && err != syscall.Errno(1) {
		return err
	}
	defer windows.CoUninitialize()
	ole32 := windows.NewLazySystemDLL("ole32.dll")
	coCreate := ole32.NewProc("CoCreateInstance")
	var sl *comObject
	hr, _, _ := coCreate.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&sl)),
	)
	if int32(hr) < 0 || sl == nil {
		return syscall.Errno(hr)
	}
	defer sl.release()
	winutil.Drain()
	if !sl.call(7, uintptr(unsafe.Pointer(descP))) ||
		!sl.call(9, uintptr(unsafe.Pointer(dirP))) ||
		!sl.call(20, uintptr(unsafe.Pointer(homeP))) {
		return syscall.EINVAL
	}
	pf := sl.query(&iidPersistFile)
	if pf == nil {
		return syscall.EINVAL
	}
	defer pf.release()
	winutil.Drain()
	if !pf.call(6, uintptr(unsafe.Pointer(linkP)), 1) {
		return syscall.EINVAL
	}
	return nil
}

func startHome(home, arg string) (uint32, error) {
	cmd := exec.Command(home, arg)
	cmd.Dir = filepath.Dir(home)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := uint32(cmd.Process.Pid)
	_ = cmd.Process.Release()
	return pid, nil
}
