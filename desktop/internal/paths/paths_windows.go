//go:build windows

package paths

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Default is %LOCALAPPDATA%\OhMyTai.
func Default() (Layout, error) {
	base, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return Layout{}, err
	}
	if !filepath.IsAbs(base) || strings.HasPrefix(base, `\\`) {
		return Layout{}, ErrUnsafe
	}
	return In(filepath.Join(base, "OhMyTai")), nil
}

const metadata = windows.READ_CONTROL | windows.FILE_READ_ATTRIBUTES
const noFollow = windows.FILE_FLAG_OPEN_REPARSE_POINT | windows.FILE_FLAG_BACKUP_SEMANTICS
const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE

// Create with a protected DACL, then use exactly the same handle checks
// for new, pre-existing and concurrently created directories. No DELETE
// sharing while the caller uses the tree.
func pinDir(name, user string, root bool) (func(), error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	if root {
		// Check the known-folder parent before creating anything through it.
		// Do not impose the application's own ACL on LocalAppData.
		parent := filepath.Dir(name)
		pp, err := windows.UTF16PtrFromString(parent)
		if err != nil {
			return nil, err
		}
		h, err := windows.CreateFile(pp, windows.FILE_READ_ATTRIBUTES, share, nil, windows.OPEN_EXISTING, noFollow, 0)
		if err != nil {
			return nil, err
		}
		defer windows.CloseHandle(h)
		if !matchesPath(h, parent, true) {
			return nil, ErrUnsafe
		}
	}
	sd, err := windows.SecurityDescriptorFromString("O:" + user + "D:P(A;OICI;FA;;;" + user + ")(A;OICI;FA;;;SY)")
	if err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	if err = windows.CreateDirectory(p, sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return nil, err
	}
	h, err := windows.CreateFile(p, metadata, share, nil, windows.OPEN_EXISTING, noFollow, 0)
	if err != nil {
		return nil, err
	}
	if !verified(h, name, user, true, root) {
		windows.CloseHandle(h)
		return nil, ErrUnsafe
	}
	return func() { windows.CloseHandle(h) }, nil
}

// VerifyFile checks a file opened with FILE_FLAG_OPEN_REPARSE_POINT,
// including the actual share-mode-zero lock and append-only log handles.
func VerifyFile(h windows.Handle, name, user string) error {
	if !verified(h, name, user, false, false) {
		return ErrUnsafe
	}
	return nil
}

func matchesPath(h windows.Handle, name string, dir bool) bool {
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil {
		return false
	}
	a := info.FileAttributes
	if a&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DEVICE) != 0 ||
		(a&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != dir || (!dir && info.NumberOfLinks != 1) {
		return false
	}
	// Also reject redirection in a parent component.
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || n == 0 || int(n) >= len(buf) ||
		!strings.EqualFold(strings.TrimPrefix(windows.UTF16ToString(buf[:n]), `\\?\`), filepath.Clean(name)) {
		return false
	}
	return true
}

func verified(h windows.Handle, name, user string, dir, root bool) bool {
	if !matchesPath(h, name, dir) {
		return false
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	return err == nil && privateDescriptor(sd, user, dir, root)
}

func privateDescriptor(sd *windows.SECURITY_DESCRIPTOR, user string, dir, root bool) bool {
	if sd == nil || !sd.IsValid() {
		return false
	}
	defer runtime.KeepAlive(sd)
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !owner.IsValid() {
		return false
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PRESENT == 0 {
		return false
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount != 2 {
		return false
	}
	var entries [2]grant
	for i := range entries {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(acl, uint32(i), &ace) != nil || ace == nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceSize < 16 {
			return false
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !sid.IsValid() || int(ace.Header.AceSize) != int(unsafe.Offsetof(ace.SidStart))+sid.Len() {
			return false
		}
		entries[i] = grant{sid.String(), uint32(ace.Mask), ace.Header.AceFlags}
	}
	return privateACL(user, owner.String(), dir, root, control&windows.SE_DACL_PROTECTED != 0, entries[:])
}

func verifyExisting(name, user string) error {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, metadata, share|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, noFollow, 0)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return VerifyFile(h, name, user)
}

func OpenLog(name, user string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, metadata|windows.FILE_APPEND_DATA|windows.SYNCHRONIZE, windows.FILE_SHARE_READ, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	if err = VerifyFile(h, name, user); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	return os.NewFile(uintptr(h), name), nil
}

func pinExistingDir(name, user string) (func(), bool, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateFile(p, metadata, share, nil, windows.OPEN_EXISTING, noFollow, 0)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	if !verified(h, name, user, true, false) {
		windows.CloseHandle(h)
		return nil, true, ErrUnsafe
	}
	return func() { windows.CloseHandle(h) }, true, nil
}

func readPrivateFile(full, user string, maxBytes int64) ([]byte, time.Time, error) {
	p, err := windows.UTF16PtrFromString(full)
	if err != nil {
		return nil, time.Time{}, err
	}
	h, err := windows.CreateFile(p, metadata|windows.FILE_READ_DATA|windows.SYNCHRONIZE, share|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return nil, time.Time{}, os.ErrNotExist
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	if err = VerifyFile(h, full, user); err != nil {
		windows.CloseHandle(h)
		return nil, time.Time{}, ErrUnsafe
	}
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &info); err != nil {
		windows.CloseHandle(h)
		return nil, time.Time{}, err
	}
	size := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	mod := time.Unix(0, info.LastWriteTime.Nanoseconds())
	if size <= 0 || size > maxBytes {
		windows.CloseHandle(h)
		return nil, mod, ErrTooLarge
	}
	f := os.NewFile(uintptr(h), full)
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, mod, err
	}
	if len(data) == 0 || int64(len(data)) > maxBytes {
		return nil, mod, ErrTooLarge
	}
	return data, mod, nil
}

func removePrivateFile(full, user string) error {
	if err := verifyExisting(full, user); err != nil {
		return ErrUnsafe
	}
	if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func touchPrivateFile(full, user string, at time.Time) error {
	p, err := windows.UTF16PtrFromString(full)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, metadata|windows.FILE_WRITE_ATTRIBUTES|windows.SYNCHRONIZE, share|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return os.ErrNotExist
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err = VerifyFile(h, full, user); err != nil {
		return ErrUnsafe
	}
	ft := windows.NsecToFiletime(at.UnixNano())
	return windows.SetFileTime(h, nil, nil, &ft)
}
