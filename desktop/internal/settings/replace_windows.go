//go:build windows

package settings

import (
	"golang.org/x/sys/windows"
)

// replaceFile uses MoveFileEx with REPLACE_EXISTING and WRITE_THROUGH so the
// rename is flushed before it returns (01-design §9.2).
func replaceFile(from, to string) error {
	f, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	t, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(f, t, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func syncDir(string) {}
