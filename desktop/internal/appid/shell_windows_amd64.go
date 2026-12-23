package appid

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows SDK ShObjIdl_core.h, ShlGuid.h and propkey.h. Shell enumeration
// and artwork run off the foreground pump on a COM-initialized thread.
var (
	shell       = windows.NewLazySystemDLL("shell32.dll")
	knownFolder = shell.NewProc("SHGetKnownFolderItem")
	parseItem   = shell.NewProc("SHCreateItemFromParsingName")
	itemID      = guid("{43826D1E-E718-42EE-BC55-A1E261C37BFE}")
	item2ID     = guid("{7E9FB0D3-919F-4307-AB2E-9B1860310C93}")
	enumID      = guid("{70629033-E363-4A28-A567-0DB78006E6D7}")
	enumHandler = guid("{94F60519-2850-4924-AA5A-D15E84868039}")
	imageID     = guid("{BCC18B79-BA16-442F-80C4-8A59C30C463B}")
	modelKey    = propertyKey{guid("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}"), 5}
	linkKey     = propertyKey{guid("{B9B4B3FC-2B51-4A42-B5D8-324146AFCF25}"), 2}
)

func guid(value string) windows.GUID { id, _ := windows.GUIDFromString(value); return id }

// withShell gives the thread a COM apartment, and with it a hidden window
// that has to be answered (see winutil.Pump). visit must therefore call
// winutil.Drain between items. DDE would add another such window.
func withShell(visit func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// S_FALSE (1) also acquires an apartment reference.
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err != nil && err != syscall.Errno(1) {
		return
	}
	defer windows.CoUninitialize()
	visit()
}

type propertyKey struct {
	Fmt windows.GUID
	Id  uint32
}
type object struct{ vtable *[24]uintptr }

// All callers own one native interface reference. Pointer arguments must
// stay live for the whole COM call, including across stack growth.
//
//go:uintptrescapes
func (o *object) call(slot int, args ...uintptr) bool {
	if o == nil {
		return false
	}
	argv := make([]uintptr, len(args)+1)
	argv[0] = uintptr(unsafe.Pointer(o))
	copy(argv[1:], args)
	hr, _, _ := syscall.SyscallN(o.vtable[slot], argv...)
	return int32(hr) >= 0
}
func (o *object) release() {
	if o != nil {
		o.call(2)
	}
}
func (o *object) query(id *windows.GUID) *object {
	var out *object
	if !o.call(0, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&out))) {
		return nil
	}
	return out
}
func (o *object) displayName() string {
	var text *uint16
	// IShellItem::GetDisplayName(SIGDN_NORMALDISPLAY)
	if !o.call(5, 0, uintptr(unsafe.Pointer(&text))) || text == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(text))
	return displayLabel(windows.UTF16PtrToString(text))
}
func (o *object) property(k *propertyKey) string {
	var text *uint16
	// IShellItem2::GetString
	if !o.call(17, uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(&text))) || text == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(text))
	return windows.UTF16PtrToString(text)
}
func shellItem(path []uint16) *object {
	if len(path) == 0 {
		return nil
	}
	var item *object
	hr, _, _ := parseItem.Call(uintptr(unsafe.Pointer(&path[0])), 0, uintptr(unsafe.Pointer(&itemID)), uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 {
		return nil
	}
	return item
}
