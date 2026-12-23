//go:build windows

package webview2

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// System runs the check against this machine.
func System() Result {
	return Check(Probe{
		EBWebView: func(system bool, key string) (string, error) {
			root := registry.CURRENT_USER
			if system {
				root = registry.LOCAL_MACHINE
			}
			k, err := registry.OpenKey(root, key, registry.READ|registry.WOW64_32KEY)
			if err != nil {
				return "", registryError(err)
			}
			defer k.Close()
			v, _, err := k.GetStringValue("EBWebView")
			return v, registryError(err)
		},
		DLLExists: func(folder string) error {
			if !filepath.IsAbs(folder) {
				exe, err := os.Executable()
				if err != nil {
					return err
				}
				folder = filepath.Join(filepath.Dir(exe), folder)
			}
			_, err := os.Stat(filepath.Join(folder, "EBWebView", "x64", "EmbeddedBrowserWebView.dll"))
			return err
		},
	})
}

func registryError(err error) error {
	if errors.Is(err, registry.ErrNotExist) {
		return os.ErrNotExist
	}
	return err
}
