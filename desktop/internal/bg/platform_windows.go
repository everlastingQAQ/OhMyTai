//go:build windows

package bg

import (
	"errors"
	"io"
	"path/filepath"
	"strings"

	"ohmytai/desktop/internal/browsersetup"
	"ohmytai/desktop/internal/browserwire"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/sitelink"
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

// systemWeb is the registry under HKCU, a pipe of its own for every helper
// and the system's word about who is at the other end.
func systemWeb(sid string, session uint32, image string) *Web {
	return &Web{
		Registry: browsersetup.CurrentUser{}, Helper: browsersetup.Helper(), Suffix: ".exe",
		Where: browserwire.Where{App: image},
		Open: func(slot int) (sitelink.Listener, error) {
			l, err := listenPipe(sid, session, browserwire.PipeKind(slot))
			if err != nil {
				return nil, err
			}
			return pipes{l}, nil
		},
		Who: func(setup *browsersetup.Setup) func(io.ReadWriteCloser) (sitelink.Peer, bool) {
			return func(conn io.ReadWriteCloser) (sitelink.Peer, bool) { return peer(conn, session, setup) }
		},
	}
}

type pipes struct{ l ipc.Listener }

func (p pipes) Accept() (io.ReadWriteCloser, error) { return p.l.Accept() }
func (p pipes) Close() error                        { return p.l.Close() }

// peer accepts a helper of ours in this session that a browser started, and
// says which browser process that was.
func peer(conn io.ReadWriteCloser, session uint32, setup *browsersetup.Setup) (sitelink.Peer, bool) {
	c, ok := conn.(interface{ ClientPID() uint32 })
	if !ok || c.ClientPID() == 0 {
		return sitelink.Peer{}, false
	}
	pid := c.ClientPID()
	s, err := winutil.ProcessSession(pid)
	if err != nil || s != session {
		return sitelink.Peer{}, false
	}
	image, err := winutil.ProcessImage(pid)
	if err != nil || !setup.IsHelper(image, winutil.SamePath) {
		return sitelink.Peer{}, false
	}
	current := setup.IsCurrent(image)
	browser, born, image, ok := winutil.Ancestor(pid, func(name string) bool { return browserOf(name) != "" })
	if !ok {
		return sitelink.Peer{}, false
	}
	return sitelink.Peer{Process: sitelink.Process{PID: browser, Born: born}, Browser: browserOf(image), Icons: current}, true
}

func browserOf(image string) string {
	switch strings.ToLower(filepath.Base(image)) {
	case "chrome.exe":
		return "chrome"
	case "msedge.exe":
		return "edge"
	}
	return ""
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
