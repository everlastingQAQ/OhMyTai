//go:build windows

package main

import (
	"errors"
	"io"

	"ohmytai/desktop/internal/browserhost"
	"ohmytai/desktop/internal/browserwire"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/winutil"
)

// dial takes the first free slot whose server is OhMyTai, in this session.
// It tries each once and never starts anything.
func dial(sidecar string) (io.ReadWriteCloser, error) {
	where, err := browserhost.ReadWhere(sidecar)
	if err != nil || where.App == "" {
		return nil, errors.New("browserhost: no application")
	}
	sid, err := winutil.UserSID()
	if err != nil {
		return nil, err
	}
	session, err := winutil.SessionID()
	if err != nil {
		return nil, err
	}
	for slot := range browserwire.Slots {
		conn, _, err := ipc.DialPipe(ipc.PipeName(sid, session, browserwire.PipeKind(slot)), 0, session, where.App)
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("browserhost: OhMyTai is not there")
}
