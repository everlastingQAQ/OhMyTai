//go:build !windows

package outfile

import (
	"errors"
	"io/fs"
	"syscall"
)

// EFBIG: the file system takes no file of that size, as FAT32 above 4 GB.
func platformFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EFBIG)
}

// Locked reports that another program holds the file, or that it may not be
// written.
func Locked(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.ETXTBSY)
}
