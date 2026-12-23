package sqlitestore

import (
	"os"

	"golang.org/x/sys/windows"
)

// FILE_ID_INFO is an eight-byte volume serial number and a 128-bit file
// identifier. A 64-bit file index alone is insufficient on ReFS.
type fileID [24]byte

func openIdentity(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

func identity(f *os.File) (fileID, error) {
	var id fileID
	var info windows.ByHandleFileInformation
	h := windows.Handle(f.Fd())
	if windows.GetFileInformationByHandle(h, &info) != nil {
		return id, ErrStorage
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		return id, ErrReplaced
	}
	if windows.GetFileInformationByHandleEx(h, windows.FileIdInfo, &id[0], uint32(len(id))) != nil {
		return id, ErrStorage
	}
	return id, nil
}
func (id fileID) matches(other fileID) bool { return id == other }
