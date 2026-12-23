//go:build windows

package ipc

import (
	"errors"
	"io"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"ohmytai/desktop/internal/winutil"
)

// Client access is exactly FILE_READ_DATA | FILE_WRITE_DATA |
// FILE_READ_ATTRIBUTES | SYNCHRONIZE (0x100083, 02-ipc §1).
const clientAccess = 0x100083

const (
	pipeRejectRemoteClients = 0x00000008
	securitySQOSPresent     = 0x00100000
	securityIdentification  = 0x00010000
)

var procWaitNamedPipeW = windows.NewLazySystemDLL("kernel32.dll").NewProc("WaitNamedPipeW")

// PipeName is \\.\pipe\OhMyTai-1-<user SID>-<session>-<kind>.
func PipeName(userSID string, session uint32, kind string) string {
	return `\\.\pipe\OhMyTai-1-` + userSID + "-" + utoa(session) + "-" + kind
}

func utoa(v uint32) string {
	if v == 0 {
		return "0"
	}
	var b [10]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

// PipeSDDL is the protected DACL: deny network logons, grant the logon SID
// the client access only, owner rights read-control only.
func PipeSDDL(userSID, logonSID string) string {
	return "O:" + userSID + "D:P(D;;GA;;;NU)(A;;0x100083;;;" + logonSID + ")(A;;RC;;;OW)"
}

// PipeListener owns the single instance of one pipe for the whole process.
type PipeListener struct {
	h         windows.Handle
	ev        windows.Handle
	stop      windows.Handle
	mu        sync.Mutex
	closed    bool
	current   *pipeConn
	accepting sync.Mutex // owns ConnectNamedPipe and publication of current
	once      sync.Once
	closeErr  error
}

// ListenPipe creates the first and only instance (FILE_FLAG_FIRST_PIPE_INSTANCE).
func ListenPipe(name, sddl string) (*PipeListener, error) {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateNamedPipe(n,
		windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|pipeRejectRemoteClients,
		1, 65536, 65536, 0, sa)
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_PIPE_BUSY) {
			return nil, ErrSquatted
		}
		return nil, err
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		windows.CloseHandle(ev)
		return nil, err
	}
	return &PipeListener{h: h, ev: ev, stop: stop}, nil
}

// Accept waits for the next client on the same handle (re-connect after
// DisconnectNamedPipe; no second instance is ever created).
func (l *PipeListener) Accept() (Conn, error) {
	l.accepting.Lock()
	defer l.accepting.Unlock()
	l.mu.Lock()
	prev := l.current
	l.current = nil
	l.mu.Unlock()
	if prev != nil {
		_ = prev.Close()
	}
	for {
		l.mu.Lock()
		closed := l.closed
		l.mu.Unlock()
		if closed {
			return nil, ErrListenerClosed
		}
		err := l.connect()
		if errors.Is(err, windows.ERROR_NO_DATA) || errors.Is(err, windows.ERROR_BROKEN_PIPE) {
			// A peer left before the handshake. Reuse this same instance.
			_ = windows.DisconnectNamedPipe(l.h)
			continue
		}
		if err != nil {
			return nil, err
		}
		c, err := newPipeConn(l.h, true)
		if err != nil {
			_ = windows.DisconnectNamedPipe(l.h)
			return nil, err
		}
		var pid uint32
		if windows.GetNamedPipeClientProcessId(l.h, &pid) == nil {
			c.pid = pid
		}
		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			_ = c.Close()
			return nil, ErrListenerClosed
		}
		l.current = c
		l.mu.Unlock()
		return c, nil
	}
}

func (l *PipeListener) connect() error {
	if err := windows.ResetEvent(l.ev); err != nil {
		return err
	}
	ov := &windows.Overlapped{HEvent: l.ev}
	err := windows.ConnectNamedPipe(l.h, ov)
	switch {
	case err == nil, errors.Is(err, windows.ERROR_PIPE_CONNECTED):
		return nil
	case errors.Is(err, windows.ERROR_IO_PENDING):
		r, waitErr := windows.WaitForMultipleObjects([]windows.Handle{l.ev, l.stop}, false, windows.INFINITE)
		var n uint32
		if r != windows.WAIT_OBJECT_0 || waitErr != nil {
			_ = windows.CancelIoEx(l.h, ov)
			_ = windows.GetOverlappedResult(l.h, ov, &n, true)
			if waitErr != nil {
				return waitErr
			}
			return ErrListenerClosed
		}
		return windows.GetOverlappedResult(l.h, ov, &n, false)
	default:
		return err
	}
}

// Close signals both a pending accept and any active stream. Do not close
// event or instance handles until all overlapped operations have retired.
func (l *PipeListener) Close() error {
	l.once.Do(func() {
		l.mu.Lock()
		l.closed = true
		current := l.current
		l.mu.Unlock()
		_ = windows.SetEvent(l.stop)
		_ = windows.CancelIoEx(l.h, nil)
		if current != nil {
			l.closeErr = current.Close()
		}
		l.accepting.Lock()
		defer l.accepting.Unlock()
		l.closeErr = errors.Join(l.closeErr, windows.CloseHandle(l.ev), windows.CloseHandle(l.stop), windows.CloseHandle(l.h))
	})
	return l.closeErr
}

// pipeConn is one connection on a pipe handle with overlapped I/O.
type pipeConn struct {
	h        windows.Handle
	server   bool // server side: Close disconnects, never closes the handle
	pid      uint32
	rev, wev windows.Handle
	stop     windows.Handle
	mu       sync.Mutex
	rd, wd   time.Time
	closed   bool
	ops      sync.WaitGroup
	once     sync.Once
	closeErr error
}

func newPipeConn(h windows.Handle, server bool) (*pipeConn, error) {
	c := &pipeConn{h: h, server: server}
	var err error
	if c.rev, err = windows.CreateEvent(nil, 1, 0, nil); err != nil {
		return nil, err
	}
	if c.wev, err = windows.CreateEvent(nil, 1, 0, nil); err != nil {
		_ = windows.CloseHandle(c.rev)
		return nil, err
	}
	if c.stop, err = windows.CreateEvent(nil, 1, 0, nil); err != nil {
		_ = windows.CloseHandle(c.rev)
		_ = windows.CloseHandle(c.wev)
		return nil, err
	}
	return c, nil
}

func (c *pipeConn) ClientPID() uint32 { return c.pid }

func (c *pipeConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.rd = t
	c.mu.Unlock()
	return nil
}

func (c *pipeConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.wd = t
	c.mu.Unlock()
	return nil
}

func (c *pipeConn) begin() (time.Time, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return time.Time{}, time.Time{}, false
	}
	c.ops.Add(1)
	return c.rd, c.wd, true
}

func (c *pipeConn) Read(b []byte) (int, error) {
	rd, _, ok := c.begin()
	if !ok {
		return 0, io.EOF
	}
	defer c.ops.Done()
	return c.do(b, rd, c.rev, func(ov *windows.Overlapped, n *uint32) error { return windows.ReadFile(c.h, b, n, ov) })
}

func (c *pipeConn) Write(b []byte) (int, error) {
	_, wd, ok := c.begin()
	if !ok {
		return 0, io.ErrClosedPipe
	}
	defer c.ops.Done()
	total := 0
	for total < len(b) {
		rest := b[total:]
		n, err := c.do(rest, wd, c.wev, func(ov *windows.Overlapped, n *uint32) error { return windows.WriteFile(c.h, rest, n, ov) })
		total += n
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, io.ErrNoProgress
		}
	}
	return total, nil
}

// do runs one overlapped operation honoring the deadline and Close: on
// expiry it cancels with CancelIoEx and collects the result.
func (c *pipeConn) do(b []byte, deadline time.Time, ev windows.Handle, start func(*windows.Overlapped, *uint32) error) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	defer runtime.KeepAlive(b)
	if !deadline.IsZero() && time.Until(deadline) <= 0 {
		return 0, os.ErrDeadlineExceeded
	}
	if err := windows.ResetEvent(ev); err != nil {
		return 0, err
	}
	ov := &windows.Overlapped{HEvent: ev}
	var n uint32
	err := start(ov, &n)
	if err != nil && !errors.Is(err, windows.ERROR_IO_PENDING) {
		return 0, mapErr(err)
	}
	if errors.Is(err, windows.ERROR_IO_PENDING) {
		wait := uint32(windows.INFINITE)
		if !deadline.IsZero() {
			d := time.Until(deadline)
			if d <= 0 {
				d = 0
			}
			wait = uint32(min(d/time.Millisecond, windows.INFINITE-1))
		}
		r, waitErr := windows.WaitForMultipleObjects([]windows.Handle{ev, c.stop}, false, wait)
		if waitErr != nil || r != windows.WAIT_OBJECT_0 {
			windows.CancelIoEx(c.h, ov)
			windows.GetOverlappedResult(c.h, ov, &n, true)
			if waitErr != nil {
				return int(n), waitErr
			}
			if r == windows.WAIT_OBJECT_0+1 {
				return int(n), io.EOF
			}
			return int(n), os.ErrDeadlineExceeded
		}
	}
	if err := windows.GetOverlappedResult(c.h, ov, &n, false); err != nil {
		return int(n), mapErr(err)
	}
	return int(n), nil
}

func mapErr(err error) error {
	switch {
	case errors.Is(err, windows.ERROR_BROKEN_PIPE), errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED),
		errors.Is(err, windows.ERROR_NO_DATA), errors.Is(err, windows.ERROR_OPERATION_ABORTED):
		return io.EOF
	}
	return err
}

// Close cancels pending operations; the server side then disconnects the
// instance so the client sees EOF, the client side closes its handle.
func (c *pipeConn) Close() error {
	c.once.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		_ = windows.SetEvent(c.stop)
		_ = windows.CancelIoEx(c.h, nil)
		c.ops.Wait()
		if c.server {
			// Flushing a server pipe waits for its peer to consume all bytes.
			// Close is the abandonment path. Any bye was acknowledged above.
			err := windows.DisconnectNamedPipe(c.h)
			if !errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) {
				c.closeErr = err
			}
		} else {
			c.closeErr = windows.CloseHandle(c.h)
		}
		c.closeErr = errors.Join(c.closeErr, windows.CloseHandle(c.rev), windows.CloseHandle(c.wev), windows.CloseHandle(c.stop))
	})
	return c.closeErr
}

// VerifyPeer is the server-side identity check: same session and the same
// image path as this process, checked before any byte is read.
func VerifyPeer(selfSession uint32, selfImage string) func(Conn) bool {
	return func(conn Conn) bool {
		pc, ok := conn.(*pipeConn)
		if !ok || pc.pid == 0 {
			return false
		}
		s, err := winutil.ProcessSession(pc.pid)
		if err != nil || s != selfSession {
			return false
		}
		img, err := winutil.ProcessImage(pc.pid)
		return err == nil && winutil.SamePath(img, selfImage)
	}
}

// DialPipe connects as a client within timeout and checks the server's
// session and image path (02-ipc §2, symmetric check). It never starts a
// server.
func DialPipe(name string, timeout time.Duration, selfSession uint32, selfImage string) (Conn, uint32, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, 0, err
	}
	deadline := time.Now().Add(timeout)
	backoff := 50 * time.Millisecond
	for {
		h, err := windows.CreateFile(n, clientAccess, 0, nil, windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED|securitySQOSPresent|securityIdentification, 0)
		if err == nil {
			var pid uint32
			if windows.GetNamedPipeServerProcessId(h, &pid) != nil {
				windows.CloseHandle(h)
				return nil, 0, errors.New("ipc: server identity unknown")
			}
			s, serr := winutil.ProcessSession(pid)
			img, ierr := winutil.ProcessImage(pid)
			if serr != nil || ierr != nil || s != selfSession || !winutil.SamePath(img, selfImage) {
				windows.CloseHandle(h)
				return nil, 0, ErrIdentity
			}
			c, err := newPipeConn(h, false)
			if err != nil {
				windows.CloseHandle(h)
				return nil, 0, err
			}
			return c, pid, nil
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil, 0, err
		}
		if errors.Is(err, windows.ERROR_PIPE_BUSY) && procWaitNamedPipeW.Find() == nil {
			procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(n)), uintptr(max(1, min(left, time.Second)/time.Millisecond)))
			continue
		}
		time.Sleep(min(backoff, left))
		backoff = min(backoff*2, time.Second)
	}
}

// ErrIdentity: the pipe server is not this program in this session.
var ErrIdentity = errors.New("ipc: server identity mismatch")
