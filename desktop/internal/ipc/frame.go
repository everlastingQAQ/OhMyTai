// Package ipc is the business-free half of the local pipe protocol v1
// (340 02-ipc-protocol): 4-byte little-endian length + one UTF-8 JSON
// object per frame, hello/welcome/bye, requests with cancellation,
// coalesced events, limits and the zero-byte disconnect rule. It does not
// import the backend or Wails; transports plug in as Conn.
package ipc

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"time"
	"unicode/utf8"
)

// Conn is one connected byte stream with deadlines (net.Pipe in tests, a
// named pipe instance on Windows).
type Conn interface {
	io.ReadWriteCloser
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
}

const (
	Magic        = "OhMyTai-IPC"
	ProtoVersion = 1
)

// Pipe kinds and roles.
const (
	PipeUI       = "ui"
	PipeCtl      = "ctl"
	RoleUI       = "ui"
	RoleActivate = "activate"
)

// Limits (02-ipc §3).
type Limits struct {
	MaxInFrame   int
	MaxInTotal   int           // per connection (ctl) or per Window (ui)
	Window       time.Duration // 0: per connection
	MaxConn      time.Duration // 0: unlimited
	MaxRequests  int           // after hello; 0: unlimited (ctl: 2)
	MaxInflight  int
	MaxOutRes    int
	MaxOutEvt    int
	WriteTimeout time.Duration
	HelloTimeout time.Duration
}

func CtlLimits() Limits {
	return Limits{MaxInFrame: 4 << 10, MaxInTotal: 16 << 10, MaxConn: 5 * time.Second, MaxRequests: 2, MaxInflight: 2,
		MaxOutRes: 4 << 10, MaxOutEvt: 0, WriteTimeout: 5 * time.Second, HelloTimeout: 2 * time.Second}
}

func UILimits() Limits {
	return Limits{MaxInFrame: 64 << 10, MaxInTotal: 1 << 20, Window: time.Minute, MaxInflight: 8,
		MaxOutRes: 16 << 20, MaxOutEvt: 64 << 10, WriteTimeout: 5 * time.Second, HelloTimeout: 2 * time.Second}
}

var errProtocol = errors.New("ipc: protocol violation")

// readFrame reads one frame of at most max bytes.
func readFrame(r io.Reader, max int) ([]byte, error) {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(h[:])
	if n == 0 || int64(n) > int64(max) {
		return nil, errProtocol
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}

// encode marshals v as a frame; it fails when the body exceeds max.
func encode(v any, max int) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 || (max > 0 && len(b) > max) {
		return nil, errTooLarge
	}
	out := make([]byte, 4+len(b))
	binary.LittleEndian.PutUint32(out, uint32(len(b)))
	copy(out[4:], b)
	return out, nil
}

var errTooLarge = errors.New("ipc: frame too large")

// envelope holds every field any frame type may carry.
type envelope struct {
	T          string          `json:"t"`
	Magic      string          `json:"magic,omitempty"`
	Proto      json.RawMessage `json:"proto,omitempty"`
	Role       string          `json:"role,omitempty"`
	Build      string          `json:"build,omitempty"`
	Client     string          `json:"client,omitempty"`
	ID         *uint64         `json:"id,omitempty"`
	M          string          `json:"m,omitempty"`
	P          json.RawMessage `json:"p,omitempty"`
	DeadlineMs int64           `json:"deadlineMs,omitempty"`
	OK         *bool           `json:"ok,omitempty"`
	R          json.RawMessage `json:"r,omitempty"`
	E          *Error          `json:"e,omitempty"`
	Seq        uint64          `json:"seq,omitempty"`
	N          string          `json:"n,omitempty"`
	Code       string          `json:"code,omitempty"`
	Epoch      string          `json:"epoch,omitempty"`
	Caps       []string        `json:"caps,omitempty"`
	Limits     json.RawMessage `json:"limits,omitempty"`
}

// parse accepts exactly one JSON object with a string "t".
func parse(b []byte) (envelope, error) {
	var e envelope
	if len(b) == 0 || b[0] != '{' {
		// fast reject of arrays and scalars; json would also refuse below
		trim := b
		for len(trim) > 0 && (trim[0] == ' ' || trim[0] == '\n' || trim[0] == '\r' || trim[0] == '\t') {
			trim = trim[1:]
		}
		if len(trim) == 0 || trim[0] != '{' {
			return e, errProtocol
		}
	}
	if !utf8.Valid(b) {
		return e, errProtocol
	}
	if err := json.Unmarshal(b, &e); err != nil || e.T == "" {
		return e, errProtocol
	}
	return e, nil
}

type protoRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// Hello is the first client frame.
type Hello struct {
	T      string     `json:"t"`
	Magic  string     `json:"magic"`
	Proto  protoRange `json:"proto"`
	Role   string     `json:"role"`
	Build  string     `json:"build"`
	Client string     `json:"client"`
}

// Welcome is the server's answer to an accepted hello.
type Welcome struct {
	T      string         `json:"t"`
	Proto  int            `json:"proto"`
	Build  string         `json:"build"`
	Epoch  string         `json:"epoch"`
	Caps   []string       `json:"caps"`
	Limits map[string]int `json:"limits"`
}

type bye struct {
	T    string `json:"t"`
	Code string `json:"code"`
}

type request struct {
	T          string `json:"t"`
	ID         uint64 `json:"id"`
	M          string `json:"m"`
	P          any    `json:"p"`
	DeadlineMs int64  `json:"deadlineMs,omitempty"`
}

type response struct {
	T  string `json:"t"`
	ID uint64 `json:"id"`
	OK bool   `json:"ok"`
	R  any    `json:"r,omitempty"`
	E  *Error `json:"e,omitempty"`
}

type cancelMsg struct {
	T  string `json:"t"`
	ID uint64 `json:"id"`
}

// Event is one server event as delivered to clients.
type Event struct {
	T   string          `json:"t"`
	Seq uint64          `json:"seq"`
	N   string          `json:"n"`
	P   json.RawMessage `json:"p"`
}
