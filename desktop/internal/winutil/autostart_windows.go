//go:build windows

package winutil

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const runValue = "OhMyTai"

// ReadAutostart reads HKCU\...\Run\OhMyTai without modifying it.
func ReadAutostart() (value string, isSZ, exists bool, err error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, err
	}
	defer k.Close()
	value, kind, err := k.GetStringValue(runValue)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, true, err
	}
	return value, kind == registry.SZ, true, nil
}

// WriteAutostart sets HKCU\...\Run\OhMyTai to `"<exe>" --background`.
func WriteAutostart(exe string) error {
	if exe == "" {
		return errors.New("autostart: unknown image")
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(runValue, AutostartValue(exe))
}

// DeleteAutostart removes HKCU\...\Run\OhMyTai if present.
func DeleteAutostart() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(runValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}
