//go:build windows

package tray

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Where the icon and the taskbar are, and how long nobody has done anything.

type iconIdentifier struct {
	Size uint32
	Wnd  uintptr
	ID   uint32
	GUID windows.GUID
}

type appBarData struct {
	Size     uint32
	Wnd      uintptr
	Callback uint32
	Edge     uint32
	Rect     Rect
	LParam   uintptr
}

// iconRect asks where the icon is. Failing that, at is where the message says
// it was used, in the two halves of its parameter.
func (t *Tray) iconRect(at uintptr) Rect {
	id := iconIdentifier{Wnd: t.hwnd, ID: 1}
	id.Size = uint32(unsafe.Sizeof(id))
	var r Rect
	if pShellNotifyIconGetRect.Find() == nil {
		if hr, _, _ := pShellNotifyIconGetRect.Call(uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&r))); hr == 0 {
			return r
		}
	}
	x, y := int32(int16(at)), int32(int16(at>>16))
	return Rect{x - 8, y - 8, x + 8, y + 8}
}

func taskbarRect() Rect {
	var d appBarData
	d.Size = uint32(unsafe.Sizeof(d))
	if ok, _, _ := pSHAppBarMessage.Call(abmGetTaskbarPos, uintptr(unsafe.Pointer(&d))); ok == 0 {
		return Rect{}
	}
	return d.Rect
}

// idle is the time since the last key or pointer input in this session.
func idle() time.Duration {
	var info struct{ Size, Time uint32 }
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := pGetLastInputInfo.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		return 0
	}
	now, _, _ := pGetTickCount.Call()
	return time.Duration(uint32(now)-info.Time) * time.Millisecond
}
