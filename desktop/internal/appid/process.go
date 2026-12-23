package appid

// Process is a borrowed view of the current foreground, never a wire type.
// A Locator allows a later user-initiated metadata read to revalidate a
// process lifetime without keeping an executable path or handle.
type Locator struct {
	PID  uint32
	Born uint64
}

type Process struct {
	Locator
	Window, Handle uintptr
	Exe            string
	Image          []uint16
}

type Inspect func(Process) (Identity, Locator)
