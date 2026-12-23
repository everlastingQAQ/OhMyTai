//go:build !windows

package paths

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Default on development hosts is <user config dir>/OhMyTai.
func Default() (Layout, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return Layout{}, err
	}
	return In(filepath.Join(base, "OhMyTai")), nil
}

// The development implementation uses no Windows security APIs. Reject
// links and non-regular files in synthetic layouts without changing modes.
func pinDir(name, user string, root bool) (func(), error) {
	if root {
		parent := filepath.Dir(name)
		if real, err := filepath.EvalSymlinks(parent); err != nil || real != parent {
			return nil, ErrUnsafe
		}
	}
	if err := os.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	st, err := os.Lstat(name)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, ErrUnsafe
	}
	return func() {}, nil
}

func verifyExisting(name, user string) error {
	st, err := os.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !st.Mode().IsRegular() {
		return ErrUnsafe
	}
	return nil
}

func OpenLog(name, user string) (*os.File, error) {
	if err := verifyExisting(name, user); err != nil {
		return nil, err
	}
	return os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
}

func pinExistingDir(name, user string) (func(), bool, error) {
	st, err := os.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, true, ErrUnsafe
	}
	return func() {}, true, nil
}

func readPrivateFile(full, user string, maxBytes int64) ([]byte, time.Time, error) {
	f, err := os.OpenFile(full, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, time.Time{}, os.ErrNotExist
	}
	if errors.Is(err, syscall.ELOOP) {
		return nil, time.Time{}, ErrUnsafe
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, time.Time{}, ErrUnsafe
	}
	if st.Size() <= 0 || st.Size() > maxBytes {
		return nil, st.ModTime(), ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, st.ModTime(), err
	}
	if len(data) == 0 || int64(len(data)) > maxBytes {
		return nil, st.ModTime(), ErrTooLarge
	}
	return data, st.ModTime(), nil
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
	st, err := os.Lstat(full)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return ErrUnsafe
	}
	return os.Chtimes(full, at, at)
}
