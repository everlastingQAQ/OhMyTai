package bg

import (
	"io"

	"ohmytai/desktop/internal/browsersetup"
	"ohmytai/desktop/internal/browserwire"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/siteicons"
	"ohmytai/desktop/internal/sitelink"
	"ohmytai/desktop/internal/websites"
)

// Web is what the website statistics need of the system.
type Web struct {
	Registry browsersetup.Registry
	// Helper is the helper program and Suffix the end of its file name.
	Helper []byte
	Suffix string
	// Where is what the helper is told about this program.
	Where browserwire.Where
	// Open makes the listener of one slot and Who says which browser a
	// connection comes from.
	Open func(slot int) (sitelink.Listener, error)
	Who  func(setup *browsersetup.Setup) func(io.ReadWriteCloser) (sitelink.Peer, bool)
}

// newWebsites joins the feature's parts, each knowing only the next one's
// contract.
func newWebsites(w Web, layout paths.Layout, user string, logf func(string, ...any)) *websites.Service {
	setup := &browsersetup.Setup{Dir: layout.Browser, Browsers: websites.Browsers,
		Registry: w.Registry, Helper: w.Helper, Suffix: w.Suffix, Where: w.Where}
	link := sitelink.New(browsersetup.Version())
	s := &websites.Service{Path: layout.Sites, Setup: setup, Link: link,
		Listener: &sitelink.Slots{Open: w.Open, Who: w.Who(setup), Link: link}, Logf: logf,
		Icons: siteicons.New(layout, user)}
	link.Changed, link.Got = s.Bump, s.TakeIcon
	return s
}
