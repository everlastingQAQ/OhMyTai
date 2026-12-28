//go:build windows

package winutil

import (
	"errors"
	"runtime"
	"strings"
	"syscall"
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

// UILanguage is the language Windows shows itself in to this user, such as
// "zh-CN"; "" when the system would not tell.
func UILanguage() string {
	tags, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil || len(tags) == 0 {
		return ""
	}
	return tags[0]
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

const rpcEChangedMode = syscall.Errno(0x80010106)

func shellOpen(target *uint16) bool {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return false
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// S_OK (0) and S_FALSE (1) acquire an apartment reference paired with
	// CoUninitialize; RPC_E_CHANGED_MODE means COM is already initialized on
	// this thread and must not be uninitialized.
	coErr := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if coErr == nil || coErr == syscall.Errno(1) {
		defer windows.CoUninitialize()
	} else if coErr != rpcEChangedMode {
		return false
	}
	return windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL) == nil
}

// OpenURL asks the shell to open an https URL (user-initiated only).
func OpenURL(url string) bool {
	if !strings.HasPrefix(url, "https://") {
		return false
	}
	u, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return false
	}
	return shellOpen(u)
}

// OpenDir asks the shell to open an existing, non-reparse local directory (user-initiated only).
func OpenDir(dir string) bool {
	if dir == "" {
		return false
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return false
	}
	attr, err := windows.GetFileAttributes(p)
	if err != nil || attr&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return false
	}
	return shellOpen(p)
}

var _ = unsafe.Pointer(nil)
