//go:build !windows

package sqlitestore

import (
	"os"

	"golang.org/x/sys/unix"
)

type fileID struct{ info os.FileInfo }

func openIdentity(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

func identity(f *os.File) (fileID, error) {
	info, err := f.Stat()
	if err != nil {
		return fileID{}, ErrStorage
	}
	if !info.Mode().IsRegular() {
		return fileID{}, ErrReplaced
	}
	return fileID{info}, nil
}

func (id fileID) matches(other fileID) bool { return os.SameFile(id.info, other.info) }
