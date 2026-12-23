//go:build windows

package bg

import (
	"errors"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/winutil"
)

func listenPipe(sid string, session uint32, kind string) (ipc.Listener, error) {
	logon, err := winutil.LogonSID()
	if err != nil {
		return nil, err
	}
	return ipc.ListenPipe(ipc.PipeName(sid, session, kind), ipc.PipeSDDL(sid, logon))
}

func verifyPeer(session uint32, image string) func(ipc.Conn) bool {
	return ipc.VerifyPeer(session, image)
}

func autostartHooks(image string) (func(bool) error, func() (bool, error)) {
	return func(on bool) error { return setAutostart(image, on) }, func() (bool, error) {
		if image == "" {
			return false, errors.New("autostart: unknown image")
		}
		value, isSZ, exists, err := winutil.ReadAutostart()
		if err != nil {
			return false, err
		}
		if !exists {
			return false, nil
		}
		// Settling writes the path as Windows names the folder, which may
		// differ in case from the one this process was started by.
		if exe, ok := winutil.ParseAutostart(value); !isSZ || !ok || !winutil.SamePath(exe, image) {
			return false, errors.New("autostart: unexpected command")
		}
		return true, nil
	}
}

// setAutostart writes or removes HKCU\...\Run\OhMyTai only when the user
// changes the option in settings (default off).
func setAutostart(exe string, on bool) error {
	if on {
		return winutil.WriteAutostart(exe)
	}
	return winutil.DeleteAutostart()
}
