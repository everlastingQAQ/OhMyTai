package desktop

import (
	"context"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

// blocked holds the sampler wherever a slow disk, process or security
// product would.
type blocked struct {
	entered chan struct{}
	release chan struct{}
}

func (b blocked) Gate() observe.Gate {
	select {
	case b.entered <- struct{}{}:
	default:
	}
	<-b.release
	return observe.Gate{Paused: true, Done: make(chan struct{})}
}
func (blocked) Submit(observe.Gate, observe.Sample) bool { return true }

// observer finds this process's own window. A running OhMyTai has one of the
// same class, which must neither answer for it nor receive the messages below.
func observer(t *testing.T) windows.HWND {
	t.Helper()
	class, _ := windows.UTF16PtrFromString("OhMyTai.Collector.Observer")
	next := user.NewProc("FindWindowExW")
	for hwnd, _, _ := next.Call(0, 0, uintptr(unsafe.Pointer(class)), 0); hwnd != 0; hwnd, _, _ = next.Call(0, hwnd, uintptr(unsafe.Pointer(class)), 0) {
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err == nil && pid == windows.GetCurrentProcessId() {
			return windows.HWND(hwnd)
		}
	}
	t.Fatal("no top-level window")
	return 0
}

func answers(t *testing.T, hwnd windows.HWND, id, w uintptr) {
	t.Helper()
	at := time.Now()
	var result uintptr
	ok, _, _ := user.NewProc("SendMessageTimeoutW").Call(uintptr(hwnd), id, w, 0, 0, 2000, uintptr(unsafe.Pointer(&result)))
	if d := time.Since(at); ok == 0 || d > time.Second {
		t.Fatalf("message %#x: answered=%v after %v", id, ok != 0, d)
	}
}

// A window that does not answer stalls broadcasts, and with them the
// desktop. The end of the Windows session is not a source fault.
func TestWindowAnswersWhileSamplerIsBlocked(t *testing.T) {
	sink := blocked{make(chan struct{}, 8), make(chan struct{})}
	out := make(chan native.Frame, 4)
	done := make(chan error, 1)
	go func() { done <- Run(t.Context(), nil, nil, sink, nil, out) }()
	<-sink.entered
	<-sink.entered // both the watcher and the sampler are waiting
	hwnd := observer(t)
	answers(t, hwnd, 0, 0)           // WM_NULL
	answers(t, hwnd, 0x10, 0)        // WM_CLOSE leaves it open
	answers(t, hwnd, 0x218, 4)       // PBT_APMSUSPEND
	answers(t, hwnd, 0x218, 7)       // PBT_APMRESUMESUSPEND
	answers(t, hwnd, 0x11, 0)        // WM_QUERYENDSESSION
	answers(t, observer(t), 0x16, 1) // WM_ENDSESSION
	close(sink.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal("end of session reported as a fault", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
	// The class and the thread are gone, so a retry can start at once.
	ctx, cancel := context.WithCancel(t.Context())
	go func() { done <- Run(ctx, nil, nil, sink, nil, out) }()
	for active.Load() == nil {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	answers(t, observer(t), 0, 0)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
