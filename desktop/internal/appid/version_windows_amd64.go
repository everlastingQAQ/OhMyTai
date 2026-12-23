package appid

import (
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	version     = windows.NewLazySystemDLL("version.dll")
	versionSize = version.NewProc("GetFileVersionInfoSizeW")
	versionRead = version.NewProc("GetFileVersionInfoW")
)

// Never ask a network drive, relative path, or shell search path for
// version resources. Missing metadata is an EXE-only identity. A stronger
// exclusion for this EXE will consequently stop it.
func localImage(path []uint16) bool {
	if len(path) < 6 || path[1] != ':' || path[2] != '\\' || path[len(path)-1] != 0 {
		return false
	}
	drive := [4]uint16{path[0], ':', '\\', 0}
	switch windows.GetDriveType(&drive[0]) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
		return true
	}
	return false
}

type resources struct {
	data   []byte
	prefix string
}

func readResources(path []uint16) resources {
	if !localImage(path) {
		return resources{}
	}
	// Bound memory even for programs with unexpected version data.
	size, _, _ := versionSize.Call(uintptr(unsafe.Pointer(&path[0])), 0)
	if size < 4 || size > 1<<20 {
		return resources{}
	}
	data := make([]byte, size)
	ok, _, _ := versionRead.Call(uintptr(unsafe.Pointer(&path[0])), 0, size, uintptr(unsafe.Pointer(&data[0])))
	if ok == 0 {
		clear(data)
		return resources{}
	}
	r := resources{data: data, prefix: `\StringFileInfo\040904b0\`}
	if langs := r.query(`\VarFileInfo\Translation`, true); len(langs) >= 2 {
		r.prefix = fmt.Sprintf(`\StringFileInfo\%04x%04x\`, langs[0], langs[1])
	}
	return r
}

func (r resources) query(key string, bytes bool) []uint16 {
	if len(r.data) == 0 {
		return nil
	}
	var ptr *uint16
	var n uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&r.data[0]), key, unsafe.Pointer(&ptr), &n); err != nil || ptr == nil {
		return nil
	}
	if bytes {
		n /= 2
	}
	start := uintptr(unsafe.Pointer(&r.data[0]))
	addr := uintptr(unsafe.Pointer(ptr))
	if n == 0 || n > 512 || addr < start || addr-start > uintptr(len(r.data)) || uintptr(n)*2 > uintptr(len(r.data))-(addr-start) {
		return nil
	}
	return unsafe.Slice(ptr, n)
}

func (r resources) field(key string) string {
	return strings.TrimSpace(windows.UTF16ToString(r.query(r.prefix+key, false)))
}

func fileIdentity(path []uint16, exe string, hint *string) Identity {
	r := readResources(path)
	defer clear(r.data)
	company, product := r.field("CompanyName"), r.field("ProductName")
	if hint != nil {
		*hint = productHint(product, company)
	}
	return Classic(exe, company, product)
}
