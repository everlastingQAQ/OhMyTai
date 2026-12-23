//go:build !windows

package instance

import (
	"os"
	"sync"
	"syscall"
)

// Mutex emulates a session mutex inside one process (development only).
type Mutex struct{ name string }

var (
	mu    sync.Mutex
	names = map[string]bool{}
)

func (m *Mutex) Release() {
	if m == nil {
		return
	}
	mu.Lock()
	delete(names, m.name)
	mu.Unlock()
}

func Create(name string) (*Mutex, bool, error) {
	mu.Lock()
	defer mu.Unlock()
	if names[name] {
		return nil, false, nil
	}
	names[name] = true
	return &Mutex{name: name}, true, nil
}

func Exists(name string) bool {
	mu.Lock()
	defer mu.Unlock()
	return names[name]
}

// Lock takes an exclusive non-blocking flock on path.
func Lock(path string) (func() error, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK {
			return nil, ErrLocked
		}
		return nil, err
	}
	return f.Close, nil
}
