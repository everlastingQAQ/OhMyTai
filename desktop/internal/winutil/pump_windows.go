//go:build windows

package winutil

import (
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procPeekMessage        = user32.NewProc("PeekMessageW")
	procDispatchMessage    = user32.NewProc("DispatchMessageW")
	procMsgWait            = user32.NewProc("MsgWaitForMultipleObjectsEx")
	procSendMessageTimeout = user32.NewProc("SendMessageTimeoutW")
	procEnumWindows        = user32.NewProc("EnumWindows")
	windowReport           = windows.NewCallback(reportWindow)
)

// Pump runs work on another goroutine and answers window messages on the
// calling thread until it returns.
//
// Every mode of the exe links Wails, whose package initialisation puts the
// main thread into a single-threaded COM apartment. COM gives such a thread
// a hidden window. A main thread that merely waits, which in the background
// is all it ever does, never answers there, and Windows counts the program
// as not responding. That window is message-only, so broadcasts pass it by
// and it is not known to have held up anything else.
func Pump(work func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	wake, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		work()
		return
	}
	defer windows.CloseHandle(wake)
	done := make(chan struct{})
	go func() {
		work()
		windows.SetEvent(wake)
		close(done)
	}()
	for {
		Drain()
		// QS_ALLINPUT, MWMO_INPUTAVAILABLE
		r, _, _ := procMsgWait.Call(1, uintptr(unsafe.Pointer(&wake)), windows.INFINITE, 0x04ff, 4)
		if uint32(r) != windows.WAIT_OBJECT_0+1 {
			<-done
			return
		}
	}
}

// Drain answers the messages that wait for the calling thread. Threads with
// a COM apartment call it between two pieces of longer work.
func Drain() {
	var m struct {
		Window  uintptr
		ID      uint32
		W, L    uintptr
		Time    uint32
		X, Y    int32
		Private uint32
	}
	for range 256 {
		r, _, _ := procPeekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1) // PM_REMOVE
		if r == 0 {
			return
		}
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

type report struct {
	ui    uint32
	lines []string
}

// Windows tells the log how fast each top-level window of this process and
// of the window process ui (0 if there is none) answers: class@thread and
// milliseconds, or "none" after a second. These are the windows that can
// hold up a broadcast. It never asks other programs.
func Windows(ui uint32) string {
	r := &report{ui: ui}
	procEnumWindows.Call(windowReport, uintptr(unsafe.Pointer(r)))
	return strings.Join(r.lines, " ")
}

func reportWindow(w windows.HWND, r *report) uintptr {
	var pid uint32
	thread, err := windows.GetWindowThreadProcessId(w, &pid)
	owner := ""
	switch {
	case err != nil || pid == 0:
		return 1
	case pid == windows.GetCurrentProcessId():
	case pid == r.ui:
		owner = "ui:"
	default:
		return 1
	}
	var class [128]uint16
	n, _ := windows.GetClassName(w, &class[0], int32(len(class)))
	at := time.Now()
	var result uintptr
	ok, _, _ := procSendMessageTimeout.Call(uintptr(w), 0, 0, 0, 0, 1000, uintptr(unsafe.Pointer(&result))) // WM_NULL
	took := "none"
	if ok != 0 {
		took = fmt.Sprint(time.Since(at).Milliseconds())
	}
	r.lines = append(r.lines, fmt.Sprintf("%s%s@%d=%s", owner, windows.UTF16ToString(class[:n]), thread, took))
	return 1
}
