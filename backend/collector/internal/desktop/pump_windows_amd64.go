package desktop

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

var (
	register    = user.NewProc("RegisterClassExW")
	unregister  = user.NewProc("UnregisterClassW")
	create      = user.NewProc("CreateWindowExW")
	destroy     = user.NewProc("DestroyWindow")
	defaultProc = user.NewProc("DefWindowProcW")
	peek        = user.NewProc("PeekMessageW")
	get         = user.NewProc("GetMessageW")
	post        = user.NewProc("PostMessageW")
	quit        = user.NewProc("PostQuitMessage")
	dispatch    = user.NewProc("DispatchMessageW")
	wait        = user.NewProc("MsgWaitForMultipleObjectsEx")
	hook        = user.NewProc("SetWinEventHook")
	unhook      = user.NewProc("UnhookWinEvent")
	subscribe   = wts.NewProc("WTSRegisterSessionNotification")
	unsubscribe = wts.NewProc("WTSUnRegisterSessionNotification")
	// Callback thunks are process-lifetime objects. Allocate just once, never
	// on every Start, and unregister the hook on its installing thread.
	windowProc = windows.NewCallback(windowMessage)
	eventProc  = windows.NewCallback(winEvent)
	active     atomic.Pointer[pump]
	errPump    = errors.New("desktop: session unavailable")
)

// A pump has two threads. One owns the hidden window and does nothing but
// answer messages. Windows waits for every top-level window on a broadcast,
// so a busy one holds up the desktop and other programs. The sampler owns
// the timer, the event callbacks and every query that can wait for another
// process, the disk or a security product. It has no window.
type pump struct {
	lookup   native.Lookup
	programs map[string]*native.Program
	revision atomic.Uint64
	wake     windows.Handle
	// Set on the window's thread, read by the sampler.
	sleeping, locked, ended, gone atomic.Bool
	hwnd                          uintptr // window's thread only
	last                          native.Key
	dirty, lost                   bool
	tabs                          selections // sampler's thread only
}
type windowClass struct {
	Size, Style               uint32
	Proc                      uintptr
	ClassExtra, WindowExtra   int32
	Instance                  windows.Handle
	Icon, Cursor, Brush, Menu uintptr
	Name                      *uint16
	SmallIcon                 uintptr
}
type message struct {
	Window uintptr
	ID     uint32
	W, L   uintptr
	Time   uint32
	X, Y   int32
}

const closeWindow = 0x8000 // WM_APP

func windowMessage(hwnd, id, w, l uintptr) uintptr {
	if p := active.Load(); p != nil && hwnd == p.hwnd {
		switch id {
		case 0x2b1: // WM_WTSSESSION_CHANGE, registered for this session only
			p.locked.Store(w == 2 || w == 4 || w == 6 || w == 7 || w == 11)
			p.changed()
			return 0
		case 0x218: // WM_POWERBROADCAST
			switch w {
			case 4:
				p.sleeping.Store(true)
			case 6, 7, 18:
				p.sleeping.Store(false)
			default:
				return 1
			}
			p.changed()
			return 1
		case 0x16: // WM_ENDSESSION
			if w != 0 {
				p.ended.Store(true)
				p.changed()
			}
			return 0
		case 0x10: // WM_CLOSE. Not a request from the user, who cannot see this window.
			return 0
		case closeWindow:
			destroy.Call(hwnd)
			return 0
		case 0x2: // WM_DESTROY
			quit.Call(0)
			return 0
		}
	}
	r, _, _ := defaultProc.Call(hwnd, id, w, l)
	return r
}

func (p *pump) changed() {
	p.revision.Add(1)
	windows.SetEvent(p.wake)
}

// FOREGROUND, and SELECTION for tab changes in a listed browser. Every list
// in every program raises the latter, also the icons on the desktop.
func events(programs map[string]*native.Program) []uintptr {
	for _, program := range programs {
		if program.Browser {
			return []uintptr{3, 0x8006}
		}
	}
	return []uintptr{3}
}

func winEvent(_, event, hwnd, _, _, _, _ uintptr) uintptr {
	if p := active.Load(); p != nil {
		// No accessibility payloads. Selection notifications only invalidate
		// possible same-window tab changes. Recheck actual ownership in the pump.
		if event == 3 {
			p.revision.Add(1)
			p.dirty = true
			p.tabs.forget()
		} else if hwnd == p.last.HWND {
			p.tabs.raise()
		}
	}
	return 0
}

// window owns the hidden top-level window (message-only windows miss power
// broadcasts) and answers its messages until it is destroyed. It reports the
// window once and closes opened as its last step. The thread is never
// unlocked, so it ends together with its message queue.
func (p *pump) window(opened chan<- uintptr) {
	runtime.LockOSThread()
	defer close(opened)
	var instance windows.Handle
	if windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &instance) != nil {
		return
	}
	name, _ := windows.UTF16PtrFromString("OhMyTai.Collector.Observer")
	wc := windowClass{Proc: windowProc, Instance: instance, Name: name}
	wc.Size = uint32(unsafe.Sizeof(wc))
	atom, _, _ := register.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return
	}
	defer unregister.Call(atom, uintptr(instance))
	hwnd, _, _ := create.Call(0, atom, 0, 0, 0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if hwnd == 0 {
		return
	}
	defer destroy.Call(hwnd) // no effect after closeWindow
	p.hwnd = hwnd
	opened <- hwnd
	for {
		var msg message
		if more, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0); int32(more) <= 0 {
			break
		}
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
	p.gone.Store(true)
	windows.SetEvent(p.wake)
}

// Run samples on this thread, which receives the out-of-context callbacks.
func Run(ctx context.Context, programs map[string]*native.Program, lookup native.Lookup, sink observe.Sink, media <-chan struct{}, out chan<- native.Frame) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	wake, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		return errPump
	}
	defer windows.CloseHandle(wake)
	p := &pump{programs: programs, lookup: lookup, wake: wake, dirty: true}
	if !active.CompareAndSwap(nil, p) {
		return errPump
	}
	defer active.Store(nil)
	opened := make(chan uintptr, 1)
	go p.window(opened)
	hwnd, ok := <-opened
	if !ok {
		return errPump
	}
	defer func() {
		post.Call(hwnd, closeWindow, 0, 0)
		for range opened {
		}
	}()
	if ok, _, _ := subscribe.Call(hwnd, 0); ok != 0 {
		defer unsubscribe.Call(hwnd)
	}
	for _, event := range events(programs) { // WINEVENT_OUTOFCONTEXT
		h, _, _ := hook.Call(event, event, 0, eventProc, 0, 0, 0)
		if h != 0 {
			defer unhook.Call(h)
		}
	}
	done := make(chan struct{})
	watch, stop := context.WithCancel(ctx)
	go func() {
		defer close(done)
		defer windows.SetEvent(wake)
		for {
			gate := sink.Gate()
			select {
			case <-watch.Done():
				return
			case <-gate.Done:
			case <-media:
			}
			windows.SetEvent(wake)
		}
	}()
	defer func() { stop(); <-done }()
	var next time.Time
	for ctx.Err() == nil {
		for range 64 {
			var msg message
			ok, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
			if ok == 0 {
				break
			}
			if msg.ID == 0x12 {
				return errPump
			}
			dispatch.Call(uintptr(unsafe.Pointer(&msg)))
			if p.dirty {
				break
			}
		}
		if p.ended.Load() {
			return nil // the Windows session ends, which is not a fault
		}
		if p.gone.Load() {
			return errPump
		}
		now := time.Now()
		tab, later := p.tabs.due(now)
		if tab {
			p.revision.Add(1)
			p.dirty = true
		}
		if p.dirty || !now.Before(next) {
			p.dirty = false
			frame := p.sample(sink.Gate())
			if frame.Gate.Paused || frame.Sample.Invalid || frame.Sample.Locked || frame.Sample.Sleeping {
				p.last = native.Key{}
				p.revision.Add(1)
			}
			select {
			case out <- frame:
			default:
				p.lost = true
				p.revision.Add(1)
			}
			next = frame.Sample.At.Add(time.Second)
		}
		timeout := max(0, time.Until(next).Milliseconds()+1)
		if later > 0 {
			timeout = min(timeout, later.Milliseconds()+1)
		}
		// QS_ALLINPUT | MWMO_INPUTAVAILABLE. No waits inside the callbacks.
		code, _, _ := wait.Call(1, uintptr(unsafe.Pointer(&wake)), uintptr(timeout), 0x04ff, 4)
		switch uint32(code) {
		case 0:
			p.dirty = true
		case 1, 258:
		default:
			return errPump
		}
	}
	return nil
}
