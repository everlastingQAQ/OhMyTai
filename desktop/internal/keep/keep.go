// Package keep puts originals aside: a new folder for each occasion, and in it
// copies that have reached the disk. It knows nothing about what they hold.
package keep

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"ohmytai/desktop/internal/durable"
)

// NewSet makes a folder under root that no earlier call made, named after now.
func NewSet(root string, now time.Time) (string, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	stamp := now.UTC().Format("20060102T150405Z")
	path := filepath.Join(root, stamp)
	for n := 2; ; n++ {
		err := os.Mkdir(path, 0o700)
		if err == nil {
			durable.SyncDir(root)
			return path, nil
		}
		if !errors.Is(err, os.ErrExist) || n > 99 {
			return "", err
		}
		number := strconv.Itoa(n)
		if n < 10 {
			number = "0" + number
		}
		path = filepath.Join(root, stamp+"-"+number)
	}
}

// Copy copies from to to, which must not exist, and returns once the copy is
// on disk.
func Copy(to, from string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Sync(), out.Close()); err == nil {
		durable.SyncDir(filepath.Dir(to))
	}
	return err
}
