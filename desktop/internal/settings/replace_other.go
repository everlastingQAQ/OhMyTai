//go:build !windows

package settings

import "os"

func replaceFile(from, to string) error { return os.Rename(from, to) }

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
