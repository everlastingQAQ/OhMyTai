//go:build !windows

package bg

import (
	"errors"

	"ohmytai/desktop/internal/ipc"
)

var errPlatform = errors.New("bg: named pipes need Windows")

func listenPipe(string, uint32, string) (ipc.Listener, error) { return nil, errPlatform }

func verifyPeer(uint32, string) func(ipc.Conn) bool { return nil }

// The pipes and the registry the extension's helper needs are Windows'.
func systemWeb(string, uint32, string) *Web { return nil }

func autostartHooks(string) (func(bool) error, func() (bool, error)) {
	var on bool
	return func(v bool) error { on = v; return nil }, func() (bool, error) { return on, nil }
}
