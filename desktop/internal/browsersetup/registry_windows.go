//go:build windows

package browsersetup

import (
	"errors"

	"golang.org/x/sys/windows/registry"

	"ohmytai/desktop/internal/browserwire"
)

// The places Chrome and Edge document for the current user. Edge also looks
// at Chrome's when it has none of its own.
var keys = map[string]string{
	"chrome": `Software\Google\Chrome\NativeMessagingHosts\` + browserwire.HostName,
	"edge":   `Software\Microsoft\Edge\NativeMessagingHosts\` + browserwire.HostName,
}

var errBrowser = errors.New("browsersetup: unknown browser")

// CurrentUser is the registry under HKCU. Nothing else is ever touched.
type CurrentUser struct{}

// Read returns the default value of the browser's key of our name. A key that
// holds anything but a plain string there is someone else's.
func (CurrentUser) Read(browser string) (string, bool, error) {
	path, ok := keys[browser]
	if !ok {
		return "", false, errBrowser
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer k.Close()
	value, kind, err := k.GetStringValue("")
	switch {
	case errors.Is(err, registry.ErrNotExist), errors.Is(err, registry.ErrUnexpectedType), err == nil && kind != registry.SZ:
		return "", true, nil
	case err != nil:
		return "", false, err
	}
	return value, true, nil
}

// Write sets the default value of our key, which it creates.
func (CurrentUser) Write(browser, value string) error {
	path, ok := keys[browser]
	if !ok {
		return errBrowser
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue("", value)
}

// Delete removes our key. One that has come to hold more than the value we
// wrote keeps the rest.
func (CurrentUser) Delete(browser string) error {
	path, ok := keys[browser]
	if !ok {
		return errBrowser
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	info, err := k.Stat()
	if err != nil {
		k.Close()
		return err
	}
	if info.SubKeyCount != 0 || info.ValueCount > 1 {
		err = k.DeleteValue("")
		k.Close()
		return err
	}
	k.Close()
	return registry.DeleteKey(registry.CURRENT_USER, path)
}
