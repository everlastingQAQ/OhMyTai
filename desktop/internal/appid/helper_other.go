//go:build !windows

package appid

import (
	"io"
	"os/exec"
)

func configureHelperCmd(*exec.Cmd) {}

func attachHelperJob(*exec.Cmd) io.Closer { return nil }
