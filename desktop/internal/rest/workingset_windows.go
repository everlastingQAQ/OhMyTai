package rest

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL         = windows.NewLazySystemDLL("kernel32.dll")
	procQueryWorkingSet = kernel32DLL.NewProc("K32QueryWorkingSet")
)

func trimWorkingSet() {
	all := ^uintptr(0)
	windows.SetProcessWorkingSetSizeEx(windows.CurrentProcess(), all, all, 0)
}

// vmCountersEx2 matches Windows VM_COUNTERS_EX2 returned by
// NtQueryInformationProcess(..., ProcessVmCounters, ...).
type vmCountersEx2 struct {
	PeakVirtualSize            uintptr
	VirtualSize                uintptr
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
	PrivateUsage               uintptr
	PrivateWorkingSetSize      uintptr
	SharedCommitUsage          uint64
}

// PrivateWorkingSet returns this process's private working set in bytes
// (matching Task Manager's WorkingSetPrivate column). If unavailable, it
// returns (0, false) without panicking.
func PrivateWorkingSet() (uint64, bool) {
	var vm vmCountersEx2
	var retLen uint32
	err := windows.NtQueryInformationProcess(
		windows.CurrentProcess(),
		windows.ProcessVmCounters,
		unsafe.Pointer(&vm),
		uint32(unsafe.Sizeof(vm)),
		&retLen,
	)
	minLen := uint32(unsafe.Offsetof(vm.PrivateWorkingSetSize) + unsafe.Sizeof(vm.PrivateWorkingSetSize))
	if err == nil && retLen >= minLen && vm.PrivateWorkingSetSize > 0 {
		return uint64(vm.PrivateWorkingSetSize), true
	}
	return queryPrivateWorkingSetFallback()
}

// queryPrivateWorkingSetFallback counts non-shared working set pages via
// K32QueryWorkingSet when VM_COUNTERS_EX2 is unavailable.
func queryPrivateWorkingSetFallback() (uint64, bool) {
	if procQueryWorkingSet.Find() != nil {
		return 0, false
	}
	const (
		initialEntries = 16384
		maxEntries     = 262144 // cap temporary buffer to ~2 MiB on 64-bit
		sharedBit      = uintptr(1 << 8)
	)
	pageSize := uint64(os.Getpagesize())
	if pageSize == 0 {
		pageSize = 4096
	}
	buf := make([]uintptr, 1+initialEntries)
	for attempt := range 2 {
		cb := uintptr(len(buf)) * unsafe.Sizeof(buf[0])
		r1, _, e1 := procQueryWorkingSet.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&buf[0])), cb)
		if r1 != 0 {
			count := buf[0]
			if count == 0 {
				return 0, false
			}
			maxCount := uintptr(len(buf) - 1)
			if count > maxCount {
				count = maxCount
			}
			var priv uint64
			for i := uintptr(0); i < count; i++ {
				if buf[1+i]&sharedBit == 0 {
					priv++
				}
			}
			if priv == 0 {
				return 0, false
			}
			return priv * pageSize, true
		}
		if attempt == 0 && e1 == windows.ERROR_BAD_LENGTH {
			const extra = uintptr(1024)
			if buf[0] == 0 || buf[0] > uintptr(maxEntries)-extra {
				return 0, false
			}
			buf = make([]uintptr, 1+int(buf[0]+extra))
			continue
		}
		return 0, false
	}
	return 0, false
}
