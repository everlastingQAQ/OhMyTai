//go:build !windows

package uiproc

import "errors"

// OpenPID is unavailable off Windows (adoption needs a process handle).
func OpenPID(uint32) (Proc, error) { return nil, errors.New("uiproc: adoption needs Windows") }
