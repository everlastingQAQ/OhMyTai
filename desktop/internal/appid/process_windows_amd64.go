package appid

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel       = windows.NewLazySystemDLL("kernel32.dll")
	modelID      = kernel.NewProc("GetApplicationUserModelId")
	familyName   = kernel.NewProc("GetPackageFamilyName")
	user         = windows.NewLazySystemDLL("user32.dll")
	allWindows   = user.NewProc("EnumWindows")
	childWindows = user.NewProc("EnumChildWindows")
	windowProc   = windows.NewCallback(windowCallback)
	querySession = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSQuerySessionInformationW")
)

// Interactive mirrors the collector's WTSInfoEx check for UI-only reads.
// The collector's pump lives in a different process from the app picker.
// Only use this session, active and affirmatively unlocked.
func Interactive() bool {
	type prefix struct{ Level, Padding, Session, State, Flags uint32 }
	var info *prefix
	var n uint32
	ok, _, _ := querySession.Call(0, 0xffffffff, 25, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&n)))
	if ok == 0 || info == nil {
		return false
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(info)))
	return uintptr(n) >= unsafe.Sizeof(*info) && info.Level == 1 && info.State == 0 && info.Flags == 1
}

// Process identity is distinct from the package family. A failed query is
// not evidence that an application is unpackaged.
func applicationID(h windows.Handle) (id string, verified bool) {
	var buf [513]uint16
	defer clear(buf[:])
	n := uint32(len(buf))
	code, _, _ := modelID.Call(uintptr(h), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&buf[0])))
	switch windows.Errno(code) {
	case windows.APPMODEL_ERROR_NO_PACKAGE:
		return "", true
	case windows.APPMODEL_ERROR_NO_APPLICATION:
		// A package can host a process without its own application ID.
		// A package-specific exclusion then cannot be checked. Only a
		// confirmed absence of a package permits the classic fallback.
		var size uint32
		status, _, _ := familyName.Call(uintptr(h), uintptr(unsafe.Pointer(&size)), 0)
		return "", windows.Errno(status) == windows.APPMODEL_ERROR_NO_PACKAGE
	case 0:
		if n > 1 && n <= uint32(len(buf)) && buf[n-1] == 0 {
			return windows.UTF16ToString(buf[:n]), true
		}
	}
	return "", false
}

func InspectProcess(p Process) (Identity, Locator) {
	return inspect(p, nil)
}

// Only the explicit picker requests product hints. A foreground sample
// keeps just the reduced identity and the locator.
func inspect(p Process, hint *string) (Identity, Locator) {
	if p.Handle == 0 || p.Born == 0 || !ValidExe(p.Exe) {
		return Identity{}, Locator{}
	}
	if strings.EqualFold(p.Exe, "ApplicationFrameHost.exe") {
		return frameApplication(p)
	}
	id, ok := applicationID(windows.Handle(p.Handle))
	if !ok {
		return Identity{}, Locator{}
	}
	if id != "" {
		return Package(id, p.Exe), p.Locator
	}
	if SharedHost(p.Exe) {
		return Identity{}, Locator{}
	}
	return fileIdentity(p.Image, p.Exe, hint), p.Locator
}

func lifetime(h windows.Handle) uint64 {
	var born, exit, kernel, cpu windows.Filetime
	if windows.GetProcessTimes(h, &born, &exit, &kernel, &cpu) != nil || exit != (windows.Filetime{}) {
		return 0
	}
	return uint64(born.HighDateTime)<<32 | uint64(born.LowDateTime)
}

// The path lives only in this call's scratch buffer. The caller must never
// retain p, slice its image for later use, or put either into an error.
func withProcess(pid uint32, w windows.HWND, visit func(Process)) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	born := lifetime(h)
	var image [1024]uint16
	defer clear(image[:])
	n := uint32(len(image))
	if born == 0 || windows.QueryFullProcessImageName(h, 0, &image[0], &n) != nil || n == 0 || n >= uint32(len(image)) {
		return false
	}
	i := n
	for i > 0 && image[i-1] != '\\' && image[i-1] != '/' {
		i--
	}
	exe := windows.UTF16ToString(image[i:n])
	if !ValidExe(exe) {
		return false
	}
	visit(Process{Locator: Locator{PID: pid, Born: born}, Handle: uintptr(h), Window: uintptr(w), Exe: exe, Image: image[:n+1]})
	if w != 0 && windowPID(w) != pid {
		return false
	}
	return lifetime(h) == born
}

func windowPID(w windows.HWND) uint32 {
	var pid uint32
	if tid, err := windows.GetWindowThreadProcessId(w, &pid); err != nil || tid == 0 {
		return 0
	}
	return pid
}

type windowList struct {
	values [512]windows.HWND
	n      int
	full   bool
}

// A single callback for the process lifetime. Never ask windows for titles.
func windowCallback(w windows.HWND, list *windowList) uintptr {
	if windows.IsWindowVisible(w) {
		if list.n == len(list.values) {
			list.full = true
			return 0
		}
		list.values[list.n] = w
		list.n++
	}
	return 1
}

// A frame can outlive its content process. Bind only one unambiguous,
// visible CoreWindow to its actual packaged app. Never reuse the last child.
func coreWindow(frame uintptr) (windows.HWND, uint32) {
	if frame == 0 {
		return 0, 0
	}
	list := new(windowList)
	childWindows.Call(frame, windowProc, uintptr(unsafe.Pointer(list)))
	if list.full {
		return 0, 0
	}
	var found windows.HWND
	var pid uint32
	for _, w := range list.values[:list.n] {
		var class [128]uint16
		n, err := windows.GetClassName(w, &class[0], int32(len(class)))
		if err != nil || n == 0 {
			return 0, 0
		}
		if windows.UTF16ToString(class[:n]) != "Windows.UI.Core.CoreWindow" {
			continue
		}
		owner := windowPID(w)
		if owner == 0 || pid != 0 && pid != owner {
			return 0, 0
		}
		found, pid = w, owner
	}
	return found, pid
}
func frameApplication(p Process) (id Identity, loc Locator) {
	w, pid := coreWindow(p.Window)
	if pid == 0 || pid == p.PID {
		return
	}
	if !withProcess(pid, w, func(child Process) {
		model, ok := applicationID(windows.Handle(child.Handle))
		if ok && model != "" {
			id, loc = Package(model, child.Exe), child.Locator
		}
	}) {
		return Identity{}, Locator{}
	}
	if again, owner := coreWindow(p.Window); again != w || owner != pid {
		return Identity{}, Locator{}
	}
	return
}
