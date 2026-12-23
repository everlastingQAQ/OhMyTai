//go:build windows

package instance

import (
	"errors"

	"golang.org/x/sys/windows"

	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/winutil"
)

// Mutex is a held named mutex handle.
type Mutex struct{ h windows.Handle }

// Release closes the handle (the name disappears with the last handle).
func (m *Mutex) Release() {
	if m != nil && m.h != 0 {
		windows.CloseHandle(m.h)
		m.h = 0
	}
}

// Create creates or opens name. owned is false when it already existed; the
// handle is then closed and nil returned.
func Create(name string) (m *Mutex, owned bool, err error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateMutex(nil, false, p)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &Mutex{h: h}, true, nil
}

// Exists probes name without creating it. Only confirmed absence may
// expose the start button or authorize a replacement window.
func Exists(name string) bool {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return true
	}
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, p)
	if err != nil {
		return !errors.Is(err, windows.ERROR_FILE_NOT_FOUND)
	}
	windows.CloseHandle(h)
	return true
}

// Lock opens path with share mode 0 and keeps the handle until release.
func Lock(path string) (release func() error, err error) {
	sid, err := winutil.UserSID()
	if err != nil {
		return nil, paths.ErrUnsafe
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return nil, ErrLocked
	}
	if err != nil {
		return nil, err
	}
	if err := paths.VerifyFile(h, path, sid); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	return func() error { return windows.CloseHandle(h) }, nil
}
