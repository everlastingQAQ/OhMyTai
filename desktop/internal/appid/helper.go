package appid

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ohmytai/desktop/internal/strictjson"
)

const (
	// MaxIconBytes caps every PNG accepted from the helper or read from icons/.
	MaxIconBytes = 48 << 10
	// DefaultHelperIdle is how long an idle --icon-helper stays alive before exiting.
	DefaultHelperIdle = 8 * time.Second
	// DefaultHelperTimeout bounds one icon helper round-trip.
	DefaultHelperTimeout = 2 * time.Second

	maxHelperReqLine  = 1024
	maxHelperRespLine = 72 << 10
)

var (
	pngMagic       = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	errLineTooLong = errors.New("appid: helper line exceeds bound")
)

// ValidKey reports whether key is a 33-character hash key (<kind><32 hex>).
func ValidKey(key string) bool {
	return len(key) == 33 && strings.ContainsRune("pvxcd", rune(key[0])) &&
		strings.Trim(key[1:], "0123456789abcdef") == ""
}

// ValidatePNG verifies raw is a bounded, structurally valid PNG header/IHDR.
func ValidatePNG(raw []byte) bool {
	if len(raw) <= len(pngMagic) || len(raw) > MaxIconBytes || !bytes.HasPrefix(raw, pngMagic) {
		return false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	return err == nil && cfg.Width >= 1 && cfg.Height >= 1 && cfg.Width <= 256 && cfg.Height <= 256
}

// DecodeIconPNG decodes base64 PNG data and verifies size and PNG header/IHDR.
func DecodeIconPNG(encoded string) ([]byte, bool) {
	if encoded == "" || len(encoded) > base64.StdEncoding.EncodedLen(MaxIconBytes) {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || !ValidatePNG(raw) {
		return nil, false
	}
	return raw, true
}

func sanitizeHint(h string) string {
	if h == "" || len(h) > 512 {
		return ""
	}
	parts := strings.Split(h, " · ")
	if len(parts) > 2 {
		return ""
	}
	var out []string
	for _, p := range parts {
		clean := displayLabel(p)
		if clean == "" {
			return ""
		}
		out = append(out, clean)
	}
	return strings.Join(out, " · ")
}

// SanitizeArtwork keeps only bounded, safe presentation fields.
func SanitizeArtwork(a Artwork) Artwork {
	var out Artwork
	if a.Label != "" {
		out.Label = displayLabel(a.Label)
	}
	if a.Hint != "" {
		out.Hint = sanitizeHint(a.Hint)
	}
	if a.PNG != "" {
		if raw, ok := DecodeIconPNG(a.PNG); ok {
			out.PNG = base64.StdEncoding.EncodeToString(raw)
		}
	}
	return out
}

type helperReq struct {
	ID   string `json:"id"`
	Exe  string `json:"exe"`
	PID  uint32 `json:"pid"`
	Born uint64 `json:"born"`
}

func readBoundedLine(r *bufio.Reader, maxLen int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(buf)+len(chunk) > maxLen+1 {
			return nil, errLineTooLong
		}
		buf = append(buf, chunk...)
		if err == nil {
			break
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			if len(buf) > maxLen {
				return nil, errLineTooLong
			}
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(buf) == 0 {
				return nil, io.EOF
			}
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	if len(buf) > 0 && buf[len(buf)-1] == '\n' {
		buf = buf[:len(buf)-1]
	}
	if len(buf) > 0 && buf[len(buf)-1] == '\r' {
		buf = buf[:len(buf)-1]
	}
	if len(buf) > maxLen {
		return nil, errLineTooLong
	}
	return buf, nil
}

// ServeIconHelper runs the short-lived --icon-helper stdin/stdout protocol loop.
// It touches no database, settings or cache directory; it exits cleanly on EOF
// or after idle without requests.
func ServeIconHelper(r io.Reader, w io.Writer, idle time.Duration, read Reader) int {
	if idle <= 0 {
		idle = DefaultHelperIdle
	}
	if read == nil {
		var cleanup func()
		read, cleanup = newSessionArtworkReader()
		defer cleanup()
	}
	type lineMsg struct {
		line []byte
		err  error
	}
	br := bufio.NewReaderSize(r, maxHelperReqLine+64)
	lines := make(chan lineMsg, 1)
	next := make(chan struct{}, 1)
	done := make(chan struct{})
	defer close(done)
	next <- struct{}{}
	go func() {
		for {
			select {
			case <-done:
				return
			case _, ok := <-next:
				if !ok {
					return
				}
			}
			line, err := readBoundedLine(br, maxHelperReqLine)
			select {
			case lines <- lineMsg{line: line, err: err}:
			case <-done:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	defer close(next)

	timer := time.NewTimer(idle)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			return 0
		case msg := <-lines:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			if msg.err != nil {
				if errors.Is(msg.err, io.EOF) {
					return 0
				}
				return 1
			}
			var req helperReq
			if strictjson.Decode(msg.line, &req) != nil {
				return 1
			}
			id := Identity{ID: req.ID, Exe: req.Exe}
			if !id.Valid() || (req.PID == 0) != (req.Born == 0) {
				return 1
			}
			art := SanitizeArtwork(read(id, Locator{PID: req.PID, Born: req.Born}))
			out, err := json.Marshal(art)
			if err != nil || len(out)+1 > maxHelperRespLine {
				return 1
			}
			out = append(out, '\n')
			if _, err := w.Write(out); err != nil {
				return 1
			}
			timer.Reset(idle)
			next <- struct{}{}
		}
	}
}

type helperProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	br     *bufio.Reader
	job    io.Closer
	done   chan struct{}
}

// IconHelperClient lazily spawns one short-lived --icon-helper subprocess on
// demand and reaps it cleanly when idle or closed.
type IconHelperClient struct {
	exe     string
	args    []string
	env     []string
	timeout time.Duration

	closed    atomic.Bool
	closeOnce sync.Once
	closeCh   chan struct{}

	mu   sync.Mutex
	proc *helperProc
}

// NewIconHelperClient creates a client that spawns "<exe> --icon-helper" on demand.
func NewIconHelperClient(exe string) *IconHelperClient {
	return &IconHelperClient{
		exe:     exe,
		args:    []string{"--icon-helper"},
		timeout: DefaultHelperTimeout,
		closeCh: make(chan struct{}),
	}
}

// Read queries the short-lived helper subprocess for live process artwork.
// Any timeout, protocol error or child failure degrades silently to Artwork{}.
func (c *IconHelperClient) Read(id Identity, loc Locator) Artwork {
	art, _ := c.ReadWithStatus(id, loc)
	return art
}

// ReadWithStatus queries the short-lived helper subprocess and reports whether
// an empty result came from a transient failure (timeout, start/pipe error, or
// client shutdown) rather than a normal empty response.
func (c *IconHelperClient) ReadWithStatus(id Identity, loc Locator) (Artwork, bool) {
	if c == nil || c.exe == "" || !id.Valid() || (loc.PID == 0) != (loc.Born == 0) {
		return Artwork{}, false
	}
	if c.closed.Load() {
		return Artwork{}, true
	}
	reqBytes, err := json.Marshal(helperReq{ID: id.ID, Exe: id.Exe, PID: loc.PID, Born: loc.Born})
	if err != nil || len(reqBytes)+1 > maxHelperReqLine {
		return Artwork{}, false
	}
	reqBytes = append(reqBytes, '\n')

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed.Load() {
		return Artwork{}, true
	}

	timeout := c.timeout
	if timeout <= 0 {
		timeout = DefaultHelperTimeout
	}

	for attempt := range 2 {
		reused := false
		if c.proc != nil {
			select {
			case <-c.proc.done:
				c.stopProcLocked(false)
			default:
				reused = true
			}
		}
		if c.proc == nil {
			if err := c.startLocked(); err != nil {
				return Artwork{}, true
			}
		}
		line, err := c.roundTripLocked(c.proc, reqBytes, timeout)
		if err != nil {
			c.stopProcLocked(false)
			if errors.Is(err, errLineTooLong) {
				return Artwork{}, false
			}
			if reused && attempt == 0 && !c.closed.Load() && !errors.Is(err, contextDeadlineErr) {
				continue
			}
			return Artwork{}, true
		}
		var art Artwork
		if strictjson.Decode(line, &art) != nil {
			c.stopProcLocked(false)
			return Artwork{}, false
		}
		if art.PNG != "" {
			if _, ok := DecodeIconPNG(art.PNG); !ok {
				c.stopProcLocked(false)
				return Artwork{}, false
			}
		}
		return SanitizeArtwork(art), false
	}
	return Artwork{}, true
}

// Close aborts any in-flight request, terminates and reaps the helper process.
func (c *IconHelperClient) Close() {
	if c == nil {
		return
	}
	c.closed.Store(true)
	c.closeOnce.Do(func() { close(c.closeCh) })
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopProcLocked(true)
}

func (c *IconHelperClient) startLocked() error {
	cmd := exec.Command(c.exe, c.args...)
	cmd.Stderr = nil
	if len(c.env) > 0 {
		cmd.Env = append(os.Environ(), c.env...)
	} else {
		cmd.Env = os.Environ()
	}
	configureHelperCmd(cmd)
	// Use explicit os.Pipe handles instead of cmd.StdinPipe/StdoutPipe so the
	// background cmd.Wait reaper never races with reads from stdout.
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return err
	}
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	if err := cmd.Start(); err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return err
	}
	// Close child ends in the parent immediately so pipe EOF propagates cleanly.
	_ = stdinR.Close()
	_ = stdoutW.Close()
	job := attachHelperJob(cmd)
	p := &helperProc{
		cmd:    cmd,
		stdin:  stdinW,
		stdout: stdoutR,
		br:     bufio.NewReaderSize(stdoutR, maxHelperRespLine+64),
		job:    job,
		done:   make(chan struct{}),
	}
	go func() {
		_ = cmd.Wait()
		if p.job != nil {
			_ = p.job.Close()
		}
		close(p.done)
	}()
	c.proc = p
	return nil
}

func (c *IconHelperClient) roundTripLocked(p *helperProc, req []byte, timeout time.Duration) ([]byte, error) {
	type reply struct {
		line []byte
		err  error
	}
	ch := make(chan reply, 1)
	go func() {
		if _, err := p.stdin.Write(req); err != nil {
			ch <- reply{err: err}
			return
		}
		line, err := readBoundedLine(p.br, maxHelperRespLine)
		ch <- reply{line: line, err: err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		return res.line, res.err
	case <-timer.C:
		return nil, contextDeadlineErr
	case <-c.closeCh:
		return nil, io.EOF
	}
}

var contextDeadlineErr = errors.New("appid: helper timeout")

func (c *IconHelperClient) stopProcLocked(graceful bool) {
	p := c.proc
	if p == nil {
		return
	}
	c.proc = nil
	_ = p.stdin.Close()
	if graceful {
		select {
		case <-p.done:
			_ = p.stdout.Close()
			return
		case <-time.After(150 * time.Millisecond):
		}
	}
	_ = p.stdout.Close()
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	select {
	case <-p.done:
	case <-time.After(2 * time.Second):
	}
}
