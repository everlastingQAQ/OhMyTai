//go:build !windows

package main

import (
	"errors"
	"io"
	"net"

	"ohmytai/desktop/internal/browserhost"
)

// dial is for tests: the development bridge listens on a socket.
func dial(sidecar string) (io.ReadWriteCloser, error) {
	where, err := browserhost.ReadWhere(sidecar)
	if err != nil || where.Socket == "" {
		return nil, errors.New("browserhost: no socket")
	}
	return net.Dial("unix", where.Socket)
}
