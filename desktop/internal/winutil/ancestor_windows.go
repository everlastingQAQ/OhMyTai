//go:build windows

package winutil

import (
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ancestors bounds the walk: a browser starts a helper directly or through
// cmd.exe.
const ancestors = 3

// Ancestor finds the nearest of pid's forebears whose image want accepts, and
// returns it with the time it started. A number that has been given out again
// is not a parent: a parent started before its child.
func Ancestor(pid uint32, want func(image string) bool) (found uint32, born uint64, image string, ok bool) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, 0, "", false
	}
	defer windows.CloseHandle(snapshot)
	parents := map[uint32]uint32{}
	entry := windows.ProcessEntry32{}
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err := windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		parents[entry.ProcessID] = entry.ParentProcessID
	}
	child := started(pid)
	for range ancestors {
		parent := parents[pid]
		at := started(parent)
		if parent == 0 || at == 0 || child == 0 || at > child {
			return 0, 0, "", false
		}
		name, err := ProcessImage(parent)
		if err != nil {
			return 0, 0, "", false
		}
		if want(filepath.Base(name)) {
			return parent, at, name, true
		}
		pid, child = parent, at
	}
	return 0, 0, "", false
}

// started is the creation time of a live process, 0 when it cannot be had.
func started(pid uint32) uint64 {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(h)
	var born, exit, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &born, &exit, &kernel, &user) != nil || exit != (windows.Filetime{}) {
		return 0
	}
	return uint64(born.HighDateTime)<<32 | uint64(born.LowDateTime)
}
