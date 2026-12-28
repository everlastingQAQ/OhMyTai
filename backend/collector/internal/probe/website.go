package probe

import (
	"context"
	"strings"

	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

// Website says which site is in front of a browser process, "" when that is
// not known. fresh: the window in front has changed since the last question,
// so only what is said from now on counts; it may wait for that until ctx
// ends.
type Website func(ctx context.Context, pid uint32, born uint64, fresh bool) string

// linked are the browsers the extension is for.
func linked(executable string) bool {
	return strings.EqualFold(executable, "chrome.exe") || strings.EqualFold(executable, "msedge.exe")
}

// websites reads the site from the link to the extension. The worker resets
// it whenever the window in front is another one.
type websites struct {
	front Website
	known bool
}

func (r *websites) Read(ctx context.Context, j native.Job) native.Site {
	fresh := !r.known
	r.known = true
	host := r.front(ctx, j.PID, j.Born, fresh)
	if host == "" {
		return native.Site{}
	}
	return native.Site{Mode: observe.Ordinary, Domain: host}
}

func (r *websites) Reset() { r.known = false }
