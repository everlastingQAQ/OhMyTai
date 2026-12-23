//go:build windows

package uiproc

import (
	"sync"

	"golang.org/x/sys/windows"
)

type handleProc struct {
	mu  sync.RWMutex
	pid uint32
	h   windows.Handle
}

func (p *handleProc) PID() uint32 { return p.pid }
func (p *handleProc) Kill() error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.h == 0 {
		return windows.ERROR_INVALID_HANDLE
	}
	return windows.TerminateProcess(p.h, 1)
}
func (p *handleProc) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.h == 0 {
		return nil
	}
	h := p.h
	p.h = 0
	return windows.CloseHandle(h)
}
func (p *handleProc) Wait() (int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.h == 0 {
		return -1, windows.ERROR_INVALID_HANDLE
	}
	if _, err := windows.WaitForSingleObject(p.h, windows.INFINITE); err != nil {
		return -1, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(p.h, &code); err != nil {
		return -1, err
	}
	return int(code), nil
}

// OpenPID takes a handle to an adopted window (01-design §6.3).
func OpenPID(pid uint32) (Proc, error) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return nil, err
	}
	return &handleProc{pid: pid, h: h}, nil
}
