package playback

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// powrprof is already in every Go process, which watches for suspend with it.
// Reading the state needs no rights and loads nothing more.
var powerInformation = windows.NewLazySystemDLL("powrprof.dll").NewProc("CallNtPowerInformation")

// System answers from this computer's execution state.
func System() Detector { return New(executionState) }

func executionState() (uint32, bool) {
	const systemExecutionState = 16
	var flags uint32
	if powerInformation.Find() != nil {
		return 0, false
	}
	status, _, _ := powerInformation.Call(systemExecutionState, 0, 0, uintptr(unsafe.Pointer(&flags)), unsafe.Sizeof(flags))
	// An NTSTATUS, of which only the low half of the register is defined.
	return flags, uint32(status) == 0
}
