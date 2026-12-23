// Package webview2 decides whether the WebView2 runtime Wails v3.1.0 would
// load is present, with the same criteria as Wails's loader
// (internal/webview2/webviewloader/find_dll_installed.go): the four
// channels in stable-first order, HKLM before HKCU, ClientState\{GUID}
// opened with WOW64_32KEY, the EBWebView value (not pv), a version of at
// least 86.0.616.0 and EmbeddedBrowserWebView.dll on disk. It reads the
// registry and the file system only and never loads WebView2.
package webview2

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Result of a precheck.
type Result struct {
	OK      bool
	Channel string // "", "beta", "dev", "canary"
	Version string
	Err     error `json:"-"` // local diagnostic only, may contain a system path
}

// Status exposes only the protocol's fixed, anonymous classifications.
func (r Result) Status() string {
	if r.Err != nil {
		return "failed"
	}
	if r.OK {
		return "ok"
	}
	return "missing"
}

// DownloadURL is opened only when the user clicks the button.
const DownloadURL = "https://developer.microsoft.com/microsoft-edge/webview2/"

// Channels in the loader's default (stable first) order.
var Channels = []struct{ Name, GUID string }{
	{"", "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"},
	{"beta", "{2CD8A007-E189-409D-A2C8-9AF4EF3C72AA}"},
	{"dev", "{0D50BFEC-CD6A-4F9A-964C-C7416E3ACB10}"},
	{"canary", "{65C35B14-6C1D-4122-AC46-7148CC9D6497}"},
}

const installKey = `Software\Microsoft\EdgeUpdate\ClientState\`

// MinVersion is kMinimumCompatibleVersion.
const MinVersion = "86.0.616.0"

// Probe abstracts the registry and file lookups so the decision is tested
// on any platform.
type Probe struct {
	// EBWebView returns the EBWebView value of key under HKLM (system) or
	// HKCU. Both probes return os.ErrNotExist only for an absent entry.
	EBWebView func(system bool, key string) (string, error)
	// DLLExists reports whether folder\EBWebView\x64\EmbeddedBrowserWebView.dll exists.
	DLLExists func(folder string) error
}

// Check applies the loader's criteria in its order.
func Check(p Probe) Result {
	for _, ch := range Channels {
		for _, system := range []bool{true, false} {
			folder, err := p.EBWebView(system, installKey+ch.GUID)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return Result{Err: err}
			}
			if err != nil || folder == "" {
				continue
			}
			v := base(folder)
			if !atLeast(v, MinVersion) {
				continue
			}
			if err := p.DLLExists(folder); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return Result{Err: err}
			}
			return Result{OK: true, Channel: ch.Name, Version: v}
		}
	}
	return Result{}
}

func base(p string) string {
	// The slash conversion also lets synthetic Windows paths run on Linux.
	return filepath.Base(strings.ReplaceAll(p, `\`, "/"))
}

// Match Wails v3.1.0 webviewloader/version.go. A channel may follow a
// space, and omitted numeric parts are zero. Each part is a signed int32.
func atLeast(v, min string) bool {
	a, ok1 := parts(v)
	b, ok2 := parts(min)
	if !ok1 || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return true
}

func parts(v string) ([4]int, bool) {
	var out [4]int
	if i := strings.IndexByte(v, ' '); i > 0 {
		v = v[:i]
	}
	f := strings.Split(v, ".")
	if len(f) > 4 {
		return out, false
	}
	for i, s := range f {
		n, err := strconv.ParseInt(s, 10, 32)
		if err != nil {
			return out, false
		}
		out[i] = int(n)
	}
	return out, true
}
