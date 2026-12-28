// Package browserwire is what the browser extension, the helper it starts and
// the background say to each other about the site in front: the names they
// know each other by, the messages and what a host name may look like.
//
// Every message is one JSON object behind a four byte little-endian length,
// the framing of Native Messaging on Windows x86. Nothing but these fields
// ever crosses: a host name is all that is said about a page, and the icon of
// that site, where it was asked for.
package browserwire

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
)

const (
	// HostName is the Native Messaging name of the helper.
	HostName = "ohmytai.sites"
	// ExtensionID follows from the "key" in the extension's manifest.
	ExtensionID = "cohcbfccckakibhagjlldkbbldphecao"
	// Origin is what a browser tells the helper about who started it.
	Origin = "chrome-extension://" + ExtensionID + "/"
	// Slots is how many helpers can be connected at once, one for each
	// browser profile that has the extension.
	Slots = 8
	// MaxMessage bounds one message either way, but for an icon.
	MaxMessage = 512
	// MaxIcon bounds the picture of an Icon, and MaxIconMessage the message
	// around it, which only ever goes from the extension to the background.
	MaxIcon        = 8 << 10
	MaxIconMessage = 12 << 10
)

// Up is what the extension says: the site in front of its own profile, ""
// for none, and its version. Ask repeats the question it answers, 0 when
// nothing was asked.
type Up struct {
	Ver  string `json:"ver"`
	Host string `json:"host"`
	Ask  uint32 `json:"ask,omitempty"`
}

// Down is what the background says. Ask wants an answer now. Have names the
// version of the extension's files on disk. Off ends the helper and is not
// passed on to the extension. Want names a site the extension has just told,
// whose icon is wanted.
//
// A helper or an extension that does not know a field would take the whole
// message for wrong: Want is said only where both are of this build.
type Down struct {
	Ask  uint32 `json:"ask,omitempty"`
	Have string `json:"have,omitempty"`
	Off  bool   `json:"off,omitempty"`
	Want string `json:"want,omitempty"`
}

// Icon is the extension's answer to Want: the site's icon as the browser has
// it, a PNG. It is its own message, so that a site is never told late or lost
// for the sake of its picture.
type Icon struct {
	Ver string `json:"ver"`
	Of  string `json:"of"`
	PNG []byte `json:"png"`
}

var ErrMessage = errors.New("browserwire: invalid message")

// The endings of names that only mean something on one network: no site on the
// internet has any of them.
var localNames = [...]string{"localhost", "local", "localdomain", "lan", "home", "corp", "internal", "home.arpa"}

// Host reports whether s is a site as it may be recorded: a lower case host
// name of at least two labels, never an address, a port or a local name. The
// extension reduces a page's URL to this before anything leaves the browser.
func Host(s string) bool { return hostForm(s) && !local(s) }

// LocalName reports whether s is refused by Host only for being a name of the
// local network. An earlier build took some of these for sites, and the list of
// endings may grow: what was kept then is not damaged for it now.
func LocalName(s string) bool { return hostForm(s) && local(s) }

func local(s string) bool {
	return slices.ContainsFunc(localNames[:], func(end string) bool { return s == end || strings.HasSuffix(s, "."+end) })
}

// hostForm is everything about a site's name but whether it is a local one.
func hostForm(s string) bool {
	if len(s) > 253 {
		return false
	}
	labels := strings.Split(s, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := range len(label) {
			if c := label[i]; (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	// An address ends in a number; a name does not.
	first := labels[len(labels)-1][0]
	return first >= 'a' && first <= 'z'
}

// Version reports whether s is an extension version.
func Version(s string) bool {
	if len(s) == 0 || len(s) > 23 {
		return false
	}
	for i := range len(s) {
		if c := s[i]; (c < '0' || c > '9') && c != '.' {
			return false
		}
	}
	return true
}

// ParseUp accepts exactly the fields of Up, each as it may be.
func ParseUp(b []byte) (Up, error) {
	var v Up
	if decode(b, &v) != nil || !Version(v.Ver) || v.Host != "" && !Host(v.Host) {
		return Up{}, ErrMessage
	}
	return v, nil
}

// ParseIcon accepts exactly the fields of Icon.
func ParseIcon(b []byte) (Icon, error) {
	var v Icon
	if decodeUpTo(b, &v, MaxIconMessage) != nil || !Version(v.Ver) || !Host(v.Of) || len(v.PNG) == 0 || len(v.PNG) > MaxIcon {
		return Icon{}, ErrMessage
	}
	return v, nil
}

// ParseDown accepts exactly the fields of Down.
func ParseDown(b []byte) (Down, error) {
	var v Down
	if decode(b, &v) != nil || v.Have != "" && !Version(v.Have) || v.Want != "" && !Host(v.Want) {
		return Down{}, ErrMessage
	}
	return v, nil
}

func decode(b []byte, v any) error { return decodeUpTo(b, v, MaxMessage) }

func decodeUpTo(b []byte, v any, most int) error {
	if len(b) == 0 || len(b) > most || b[0] != '{' {
		return ErrMessage
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.InputOffset() != int64(len(b)) {
		return ErrMessage
	}
	return nil
}

// Read returns the body of the next message. A length out of bounds is an
// error: what follows can no longer be told apart.
func Read(r io.Reader) ([]byte, error) { return readUpTo(r, MaxMessage) }

// ReadUp is Read for what comes from the extension, which may be an Icon.
func ReadUp(r io.Reader) ([]byte, error) { return readUpTo(r, MaxIconMessage) }

func readUpTo(r io.Reader, most uint32) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(head[:])
	if n == 0 || n > most {
		return nil, ErrMessage
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}

// Write sends v, an Up, a Down or an Icon, in one write.
func Write(w io.Writer, v any) error {
	body, err := json.Marshal(v)
	most := MaxMessage
	if _, icon := v.(Icon); icon {
		most = MaxIconMessage
	}
	if err != nil || len(body) > most {
		return ErrMessage
	}
	out := make([]byte, 4, 4+len(body))
	binary.LittleEndian.PutUint32(out, uint32(len(body)))
	_, err = w.Write(append(out, body...))
	return err
}

// PipeKind names one slot's pipe.
func PipeKind(slot int) string { return "web" + string(rune('0'+slot)) }

// Sidecar is the file beside the helper that says where OhMyTai is.
const Sidecar = "browserhost.json"

// Where is the content of the sidecar. App is OhMyTai.exe, which the helper
// expects at the other end of its pipe. Socket takes the place of the pipe on
// systems that have none, for tests.
type Where struct {
	App    string `json:"app,omitempty"`
	Socket string `json:"socket,omitempty"`
}
