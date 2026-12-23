//go:build windows

package winutil

import (
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// These tests need Windows or Wine: GOOS=windows go test -c, then run it.

func hiddenWindow(t *testing.T) uintptr {
	t.Helper()
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	return hwnd
}

func answered(hwnd uintptr, wait time.Duration) bool {
	var result uintptr
	r, _, _ := procSendMessageTimeout.Call(hwnd, 0, 0, 0, 0, uintptr(wait.Milliseconds()), uintptr(unsafe.Pointer(&result)))
	return r != 0
}

func TestPumpAnswersWhileWorkWaits(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hwnd := hiddenWindow(t)
	defer user32.NewProc("DestroyWindow").Call(hwnd)

	// Without Pump: this thread only waits.
	plain := make(chan bool)
	go func() { plain <- answered(hwnd, 300*time.Millisecond) }()
	if <-plain {
		t.Fatal("a waiting thread answered, so this test proves nothing")
	}

	returned := false
	Pump(func() {
		for range 5 {
			at := time.Now()
			if !answered(hwnd, 2*time.Second) || time.Since(at) > time.Second {
				t.Error("no answer after", time.Since(at))
			}
			time.Sleep(20 * time.Millisecond)
		}
		if s := Windows(0); !strings.Contains(s, "Static@") || strings.Contains(s, "none") {
			t.Error(s)
		}
		returned = true
	})
	if !returned {
		t.Fatal("returned before the work was done")
	}
}

func TestDrainAnswersBetweenItems(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hwnd := hiddenWindow(t)
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	got := make(chan bool, 1)
	go func() { got <- answered(hwnd, 2*time.Second) }()
	for range 100 {
		time.Sleep(10 * time.Millisecond) // one item
		Drain()
		select {
		case ok := <-got:
			if !ok {
				t.Fatal("timed out")
			}
			return
		default:
		}
	}
	t.Fatal("never answered")
}
