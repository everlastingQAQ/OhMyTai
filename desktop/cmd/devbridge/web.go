//go:build devbridge

// Website statistics on Linux, for tests with a real browser: the helper's
// Linux build talks over a socket instead of a pipe, the registration is a
// file in the browser's profile, and the foreground is what the test says it
// is. Everything from the helper to the database is the program's own.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
	"ohmytai/backend/collector/simulate"
	"ohmytai/desktop/internal/bg"
	"ohmytai/desktop/internal/browsersetup"
	"ohmytai/desktop/internal/browserwire"
	"ohmytai/desktop/internal/sitelink"
)

// profiles stands for the registry: a browser looks for its helpers in its
// profile folder.
type profiles map[string]string

func (p profiles) path(browser string) string {
	if p[browser] == "" {
		return ""
	}
	return filepath.Join(p[browser], "NativeMessagingHosts", browserwire.HostName+".json")
}

func (p profiles) Read(browser string) (string, bool, error) {
	b, err := os.ReadFile(p.path(browser))
	if err != nil {
		return "", false, nil
	}
	var v struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(b, &v) != nil || !strings.Contains(v.Path, "browserhost-") {
		return "another program's", true, nil
	}
	return filepath.Join(filepath.Dir(v.Path), browserwire.HostName+".json"), true, nil
}

func (p profiles) Write(browser, value string) error {
	if p.path(browser) == "" {
		return nil
	}
	b, err := os.ReadFile(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.path(browser)), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p.path(browser), b, 0o600)
}

func (p profiles) Delete(browser string) error { return os.Remove(p.path(browser)) }

// socket hands the connections of one socket to whichever slot waits.
type socket struct {
	once  sync.Once
	path  string
	conns chan net.Conn
	err   error
}

type slot struct {
	s    *socket
	done chan struct{}
	once sync.Once
}

func (s *socket) open(int) (sitelink.Listener, error) {
	s.once.Do(func() {
		_ = os.Remove(s.path)
		l, err := net.Listen("unix", s.path)
		if err != nil {
			s.err = err
			return
		}
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				s.conns <- c
			}
		}()
	})
	return &slot{s: s, done: make(chan struct{})}, s.err
}

func (l *slot) Accept() (io.ReadWriteCloser, error) {
	select {
	case c := <-l.s.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *slot) Close() error { l.once.Do(func() { close(l.done) }); return nil }

// process is a live process's parent and start time.
func process(pid uint32) (parent uint32, born uint64) {
	b, err := os.ReadFile("/proc/" + strconv.FormatUint(uint64(pid), 10) + "/stat")
	if err != nil {
		return 0, 0
	}
	// The name in the second field may hold anything.
	f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
	if len(f) < 20 {
		return 0, 0
	}
	p, _ := strconv.ParseUint(f[1], 10, 32)
	born, _ = strconv.ParseUint(f[19], 10, 64)
	return uint32(p), born
}

func exe(pid uint32) string {
	path, _ := os.Readlink("/proc/" + strconv.FormatUint(uint64(pid), 10) + "/exe")
	return strings.TrimSuffix(path, " (deleted)")
}

// linuxPeer is what Windows says about a pipe's client, asked of the kernel.
func linuxPeer(setup *browsersetup.Setup) func(io.ReadWriteCloser) (sitelink.Peer, bool) {
	return func(conn io.ReadWriteCloser) (sitelink.Peer, bool) {
		raw, err := conn.(*net.UnixConn).SyscallConn()
		if err != nil {
			return sitelink.Peer{}, false
		}
		var cred *syscall.Ucred
		if raw.Control(func(fd uintptr) {
			cred, err = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		}) != nil || err != nil {
			return sitelink.Peer{}, false
		}
		pid := uint32(cred.Pid)
		image := exe(pid)
		if !setup.IsHelper(image, func(a, b string) bool { return a == b }) {
			return sitelink.Peer{}, false
		}
		parent, _ := process(pid)
		_, born := process(parent)
		if born == 0 || filepath.Base(exe(parent)) != "chrome" {
			return sitelink.Peer{}, false
		}
		return sitelink.Peer{Process: sitelink.Process{PID: parent, Born: born}, Browser: "chrome", Icons: setup.IsCurrent(image)}, true
	}
}

// foreground is what the test last said is in front, read once a second and at
// every change.
type foreground struct {
	mu      sync.Mutex
	window  simulate.Window
	idle    bool
	changed chan struct{}
}

func (f *foreground) frames(ctx context.Context) <-chan simulate.Frame {
	out := make(chan simulate.Frame, 4)
	go func() {
		start, input := time.Now(), uint32(0)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			case <-f.changed:
			}
			now := time.Now()
			at := uint64(1_000_000 + now.Sub(start).Milliseconds())
			f.mu.Lock()
			if !f.idle {
				input = uint32(at)
			}
			frame := simulate.Frame{Window: f.window, Sample: observe.Sample{At: now, Tick: at, Input: input}}
			f.mu.Unlock()
			select {
			case out <- frame:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

func (f *foreground) serve(mux *http.ServeMux) {
	mux.HandleFunc("POST /bridge/front", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Executable string `json:"executable"`
			PID        uint32 `json:"pid"`
			HWND       uint64 `json:"hwnd"`
			Idle       bool   `json:"idle"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		_, born := process(q.PID)
		if born == 0 {
			born = uint64(q.PID) * 10
		}
		next := simulate.Window{Executable: q.Executable, PID: q.PID, Born: born, HWND: uintptr(q.HWND)}
		f.mu.Lock()
		changed := next != f.window || q.Idle != f.idle
		f.window, f.idle = next, q.Idle
		f.mu.Unlock()
		if changed {
			select {
			case f.changed <- struct{}{}:
			default:
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("null"))
	})
}

func (f *foreground) start(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error) {
	return collector.StartSource(ctx, st, simulate.Source(st, cfg, f.frames(ctx)), cfg.Paused)
}

// web is the Linux stand-in for what the background takes from Windows.
func web(data, helper string, registry profiles) (*bg.Web, error) {
	program, err := os.ReadFile(helper)
	if err != nil {
		return nil, err
	}
	s := &socket{path: filepath.Join(data, "web.sock"), conns: make(chan net.Conn)}
	return &bg.Web{Registry: registry, Helper: program, Where: browserwire.Where{Socket: s.path}, Open: s.open, Who: linuxPeer}, nil
}
