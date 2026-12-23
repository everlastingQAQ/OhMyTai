//go:build windows

package winutil

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
)

// UserSID is the current token's user SID as a string.
func UserSID() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

// LogonSID is the token group with SE_GROUP_LOGON_ID.
func LogonSID() (string, error) {
	g, err := windows.GetCurrentProcessToken().GetTokenGroups()
	if err != nil {
		return "", err
	}
	for _, a := range g.AllGroups() {
		if a.Attributes&windows.SE_GROUP_LOGON_ID == windows.SE_GROUP_LOGON_ID {
			return a.Sid.String(), nil
		}
	}
	return "", errors.New("winutil: no logon SID")
}

// SessionID of this process.
func SessionID() (uint32, error) { return ProcessSession(windows.GetCurrentProcessId()) }

// ProcessSession returns the session of pid.
func ProcessSession(pid uint32) (uint32, error) {
	var s uint32
	err := windows.ProcessIdToSessionId(pid, &s)
	return s, err
}

// ImagePath of this process.
func ImagePath() (string, error) { return ProcessImage(windows.GetCurrentProcessId()) }

// ProcessImage returns the full image path of pid (limited query right).
func ProcessImage(pid uint32) (string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
}

// Elevated reports an elevated token (refused: 01-design §2.1).
func Elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// MessageBox shows a modal Win32 message box and returns the button id.
func MessageBox(title, text string, flags uint32) int {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	r, _ := windows.MessageBox(0, m, t, flags)
	return int(r)
}

// AllowForeground lets pid take the foreground (activation → background → ui).
func AllowForeground(pid uint32) {
	if procAllowSetForegroundWindow.Find() == nil {
		procAllowSetForegroundWindow.Call(uintptr(pid))
	}
}

// OpenURL asks the shell to open an https URL (user-initiated only).
func OpenURL(url string) {
	verb, _ := windows.UTF16PtrFromString("open")
	u, _ := windows.UTF16PtrFromString(url)
	_ = windows.ShellExecute(0, verb, u, nil, nil, windows.SW_SHOWNORMAL)
}

var _ = unsafe.Pointer(nil)
