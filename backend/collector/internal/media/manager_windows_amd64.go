package media

import (
	"context"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"ohmytai/backend/collector/internal/com"
)

var (
	factory        = com.Base.NewProc("RoGetActivationFactory")
	newString      = com.Base.NewProc("WindowsCreateString")
	freeString     = com.Base.NewProc("WindowsDeleteString")
	compareString  = com.Base.NewProc("WindowsCompareStringOrdinal")
	managerStatics = windows.GUID{Data1: 0x2050c4ee, Data2: 0x11a0, Data3: 0x57de, Data4: [8]byte{0xae, 0xd7, 0xc9, 0x7c, 0x70, 0x33, 0x82, 0x45}}
	asyncInfo      = windows.GUID{Data1: 0x36, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
)

func hstring(value string) uintptr {
	u, err := windows.UTF16FromString(value)
	if err != nil {
		return 0
	}
	var h uintptr
	hr, _, _ := newString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	if int32(hr) < 0 {
		return 0
	}
	return h
}

// IGlobalSystemMediaTransportControlsSessionManagerStatics.RequestAsync.
// Poll IAsyncInfo.Status only on this worker. Cancel an unfinished request;
// never Close an operation that is still Started.
func manager(ctx context.Context) *com.Object {
	name := hstring("Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager")
	if name == 0 {
		return nil
	}
	defer freeString.Call(name)
	var statics *com.Object
	hr, _, _ := factory.Call(name, uintptr(unsafe.Pointer(&managerStatics)), uintptr(unsafe.Pointer(&statics)))
	if int32(hr) < 0 || statics == nil {
		return nil
	}
	defer statics.Release()
	op := statics.Get(6)
	if op == nil {
		return nil
	}
	defer op.Release()
	var info *com.Object
	if !op.Call(0, uintptr(unsafe.Pointer(&asyncInfo)), uintptr(unsafe.Pointer(&info))) || info == nil {
		return nil
	}
	defer info.Release()
	for {
		status, ok := info.Int(7)
		if !ok || ctx.Err() != nil {
			info.Call(9)
			return nil
		}
		if status != 0 {
			defer info.Call(10)
			if status != 1 {
				return nil
			}
			return op.Get(8)
		}
		select {
		case <-ctx.Done():
			info.Call(9)
			return nil
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// Compare HSTRINGs in place. No source text is copied out of WinRT.
func matches(session *com.Object, ids []string) (bool, bool) {
	var source uintptr
	if !session.Call(6, uintptr(unsafe.Pointer(&source))) || source == 0 {
		return false, false
	}
	defer freeString.Call(source)
	for _, id := range ids {
		h := hstring(id)
		if h == 0 {
			return false, false
		}
		var order int32
		hr, _, _ := compareString.Call(source, h, uintptr(unsafe.Pointer(&order)))
		freeString.Call(h)
		if int32(hr) < 0 {
			return false, false
		}
		if order == 0 {
			return true, true
		}
	}
	return false, true
}
