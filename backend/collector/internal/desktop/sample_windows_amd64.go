// Package desktop observes the interactive session and its one foreground.
// No keyboard or mouse hooks, window text, command lines or per-screen scans.
package desktop

import (
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

var (
	user         = windows.NewLazySystemDLL("user32.dll")
	wts          = windows.NewLazySystemDLL("wtsapi32.dll")
	querySession = wts.NewProc("WTSQuerySessionInformationW")
	getLastInput = user.NewProc("GetLastInputInfo")
	foreground   = user.NewProc("GetForegroundWindow")
	processID    = user.NewProc("GetWindowThreadProcessId")
	visible      = user.NewProc("IsWindowVisible")
	minimized    = user.NewProc("IsIconic")
	getRect      = user.NewProc("GetWindowRect")
	monitorFor   = user.NewProc("MonitorFromWindow")
	monitorInfo  = user.NewProc("GetMonitorInfoW")
	ticks        = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount64")
)

// Only the aligned prefix of WTSINFOEXW is accessed. WTS_CURRENT_SESSION
// selects this process's session, including when running under Remote Desktop.
func sessionState() (locked, ok bool) {
	type prefix struct {
		Level, Padding, Session, State, Flags uint32
	}
	var info *prefix
	var n uint32
	r, _, _ := querySession.Call(0, 0xffffffff, 25, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || info == nil {
		return false, false
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(info)))
	if uintptr(n) < unsafe.Sizeof(*info) || info.Level != 1 || info.Flags > 1 {
		return false, false
	}
	return info.State != 0 || info.Flags == 0, true
}

func (p *pump) sample(g observe.Gate) native.Frame {
	s := observe.Sample{Lost: p.lost, Sleeping: p.sleeping.Load()}
	p.lost = false
	// The window's thread can report a change at any point from here on.
	// Only a revision from before this sample can expose it.
	revision := p.revision.Load()
	// A WTS stop notification wins immediately. Subsequent polls repair a
	// missed unlock or disconnect. A failed verification always fails closed.
	if !s.Sleeping {
		locked, ok := sessionState()
		s.Locked = p.locked.Swap(false) || locked
		s.Invalid = !ok
	}
	select {
	case <-g.Done:
		s.Invalid = true
	default:
	}
	if !g.Paused && !s.Sleeping && !s.Locked && !s.Invalid {
		var input struct{ Size, Time uint32 }
		input.Size = uint32(unsafe.Sizeof(input))
		r, _, _ := getLastInput.Call(uintptr(unsafe.Pointer(&input)))
		s.Invalid = r == 0
		s.Input = input.Time
	}
	tick, _, _ := ticks.Call()
	s.Tick, s.At = uint64(tick), time.Now()
	f := native.Frame{Gate: g, Sample: s}
	if g.Paused || s.Sleeping || s.Locked || s.Invalid {
		return f
	}
	select {
	case <-g.Done:
		return f
	default:
	}
	t := target(p.programs, p.lookup)
	if t.Key != p.last {
		p.revision.Add(1)
		revision++
		p.last = t.Key
	}
	t.Revision = revision
	if t.Program != nil {
		f.Sample.App = t.Program.App
		f.Sample.Browser = t.Program.Browser
		f.Target = t
	}
	return f
}

func owner() (hwnd uintptr, pid uint32) {
	hwnd, _, _ = foreground.Call()
	if hwnd == 0 {
		return 0, 0
	}
	v, _, _ := visible.Call(hwnd)
	iconic, _, _ := minimized.Call(hwnd)
	if v == 0 || iconic != 0 {
		return 0, 0
	}
	r, _, _ := processID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if r == 0 {
		return 0, 0
	}
	return
}

func started(h windows.Handle) uint64 {
	var born, exit, kernel, cpu windows.Filetime
	if windows.GetProcessTimes(h, &born, &exit, &kernel, &cpu) != nil || exit != (windows.Filetime{}) {
		return 0
	}
	return uint64(born.HighDateTime)<<32 | uint64(born.LowDateTime)
}

// Current binds a delayed probe to the same window and process lifetime.
func Current(k native.Key) bool {
	p := active.Load()
	if p == nil || p.revision.Load() != k.Revision {
		return false
	}
	hwnd, pid := owner()
	if hwnd == 0 || hwnd != k.HWND || pid != k.PID {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	return k.Born != 0 && started(h) == k.Born && p.revision.Load() == k.Revision
}

func target(programs map[string]*native.Program, lookup native.Lookup) native.Target {
	hwnd, pid := owner()
	if hwnd == 0 || pid == 0 {
		return native.Target{}
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return native.Target{}
	}
	defer windows.CloseHandle(h)
	born := started(h)
	if born == 0 {
		return native.Target{}
	}
	// Reduce the image to a catalog lookup here. Never construct a Go path.
	var buf [1024]uint16
	defer clear(buf[:])
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil || n == 0 || int(n) > len(buf) {
		return native.Target{}
	}
	i := n
	for i > 0 && buf[i-1] != '\\' && buf[i-1] != '/' {
		i--
	}
	exe := windows.UTF16ToString(buf[i:n])
	program := programs[strings.ToLower(exe)]
	if lookup != nil {
		if n >= uint32(len(buf)) {
			return native.Target{}
		}
		app := lookup(native.Foreground{Key: native.Key{HWND: hwnd, PID: pid, Born: born}, Handle: uintptr(h), Executable: exe, Image: buf[:n+1]})
		// The owner or session could have changed while resolving identity.
		if locked, ok := sessionState(); !ok || locked || app == "" || started(h) != born {
			return native.Target{}
		}
		program = &native.Program{App: app}
	}
	check, ownerPID := owner()
	if program == nil || check != hwnd || ownerPID != pid {
		return native.Target{}
	}
	return native.Target{Key: native.Key{HWND: hwnd, PID: pid, Born: born}, Program: program}
}

func Fullscreen(hwnd uintptr) bool {
	type rect struct{ Left, Top, Right, Bottom int32 }
	var r rect
	var m struct {
		Size         uint32
		Screen, Work rect
		Flags        uint32
	}
	m.Size = uint32(unsafe.Sizeof(m))
	monitor, _, _ := monitorFor.Call(hwnd, 0)
	ok, _, _ := monitorInfo.Call(monitor, uintptr(unsafe.Pointer(&m)))
	if monitor == 0 || ok == 0 {
		return false
	}
	ok, _, _ = getRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return ok != 0 && r == m.Screen
}
