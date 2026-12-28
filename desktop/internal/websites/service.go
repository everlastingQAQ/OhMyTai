package websites

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// The browsers the extension is for, as they are shown.
var Browsers = []string{"chrome", "edge"}

// Setup puts what the browser needs on this computer, and takes away the
// registration.
type Setup interface {
	// Install writes the extension's folder, the helper and its description.
	Install() error
	// Register tells the browsers where the helper is. taken lists those where
	// someone else's entry of the same name was left alone.
	Register() (taken []string, err error)
	// Unregister takes away the entries that are ours.
	Unregister() error
	// Folder is the extension to be loaded into a browser.
	Folder() string
}

// Link is what the running helpers say.
type Link interface {
	Front(ctx context.Context, pid uint32, born uint64, fresh bool) string
	Connected() map[string]bool
	// Want asks for the icon of a site the browser process has in front. It
	// does not wait; what comes is handed to TakeIcon.
	Want(pid uint32, born uint64, host string)
	// Again lets an answered Want for host be asked once more.
	Again(host string)
}

// Icons keeps the sites' own icons.
type Icons interface {
	// Wants reports that host's icon is missing or old.
	Wants(host string) bool
	// Put keeps a picture that came for host, and reports a change.
	Put(host string, png []byte) bool
	// Get is host's icon as a PNG, or nil.
	Get(host string) []byte
	// Forget removes the icons of these sites and of those under them.
	Forget(sites ...string)
}

// Listener takes the helpers' connections while the switch is on.
type Listener interface {
	Start() error
	// Close drops them; off ends the helpers.
	Close(off bool)
}

// Browser is one row of what the settings show.
type Browser struct {
	ID        string `json:"id"`
	Connected bool   `json:"connected"`
	Taken     bool   `json:"taken,omitempty"`
}

// View is what the settings show.
type View struct {
	Rev     uint64 `json:"rev"`
	Enabled bool   `json:"enabled"`
	// File says what became of sites.json when it could not be used.
	File string `json:"file,omitempty"`
	// Failed: the switch is on but the computer could not be set up.
	Failed   bool      `json:"failed,omitempty"`
	Folder   string    `json:"folder"`
	Browsers []Browser `json:"browsers"`
	Omit     []string  `json:"omit"`
}

var (
	ErrClosed   = errors.New("websites: not ready")
	ErrReadOnly = errors.New("websites: the file is not ours to change")
	ErrSite     = errors.New("websites: not the name of a site")
	ErrFull     = errors.New("websites: too many sites left out")
)

// Change is one change asked for.
type Change struct {
	Enabled *bool  `json:"enabled,omitempty"`
	Omit    string `json:"omit,omitempty"` // a site to leave out, as typed
	Keep    string `json:"keep,omitempty"` // a site to record again
}

// Service holds the feature. Open reads the file, so call it only once the
// data directory is this process's own.
type Service struct {
	Path     string
	Setup    Setup
	Link     Link
	Listener Listener
	// Icons may be nil: then every site keeps its letter.
	Icons Icons
	// Changed is told the new revision. It must not block.
	Changed func(rev uint64)
	Logf    func(string, ...any)

	// jobs orders what touches the computer; mu guards what is asked about.
	jobs      sync.Mutex
	mu        sync.Mutex
	doc       Doc
	state     string
	open      bool
	closed    bool
	listening bool
	failed    bool
	taken     []string
	rev       uint64
}

// Open reads the file and does what it says.
func (s *Service) Open() {
	s.jobs.Lock()
	defer s.jobs.Unlock()
	if s.closed {
		return
	}
	doc, state := Load(s.Path, time.Now())
	s.mu.Lock()
	s.doc, s.state, s.open = doc, state, true
	s.mu.Unlock()
	// What is left out, by this file or a restored one, keeps no icon.
	s.forget(doc.Omit...)
	s.apply()
}

// Reload is Open again after the file may have been replaced.
func (s *Service) Reload() {
	s.mu.Lock()
	open := s.open
	s.mu.Unlock()
	if open {
		s.Open()
	}
}

// Close stops listening. The registration stays: it belongs to the switch,
// not to whether OhMyTai runs.
func (s *Service) Close() {
	s.jobs.Lock()
	defer s.jobs.Unlock()
	s.mu.Lock()
	listening := s.listening
	s.open, s.listening, s.closed = false, false, true
	s.mu.Unlock()
	if listening {
		s.Listener.Close(false)
	}
}

// apply brings the computer in line with the switch. The caller holds jobs.
func (s *Service) apply() {
	s.mu.Lock()
	on, listening, state := s.doc.Enabled, s.listening, s.state
	s.mu.Unlock()
	failed := false
	var taken []string
	if on {
		err := s.Setup.Install()
		if err == nil && !listening {
			err = s.Listener.Start()
			listening = err == nil
		}
		if err == nil {
			taken, err = s.Setup.Register()
		}
		if err != nil {
			failed = true
			s.logf("websites_setup ok=false")
		}
	} else {
		// A file that cannot be read says nothing about the switch: what an
		// earlier or later program registered stays.
		if Writable(state) && s.Setup.Unregister() != nil {
			failed = true
			s.logf("websites_unregister ok=false")
		}
		if listening {
			s.Listener.Close(true)
			listening = false
		}
	}
	s.mu.Lock()
	s.listening, s.failed, s.taken = listening, failed, taken
	s.mu.Unlock()
	s.Bump()
}

// Bump tells that the view has changed.
func (s *Service) Bump() {
	s.mu.Lock()
	s.rev++
	rev := s.rev
	s.mu.Unlock()
	if s.Changed != nil {
		s.Changed(rev)
	}
}

// View is what the settings show.
func (s *Service) View() (View, error) {
	connected := s.Link.Connected()
	folder := s.Setup.Folder()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return View{}, ErrClosed
	}
	v := View{Rev: s.rev, Enabled: s.doc.Enabled, File: s.state, Failed: s.failed, Folder: folder, Omit: slices.Clone(s.doc.Omit)}
	for _, id := range Browsers {
		v.Browsers = append(v.Browsers, Browser{ID: id, Connected: s.doc.Enabled && connected[id], Taken: slices.Contains(s.taken, id)})
	}
	return v, nil
}

// Update makes one change and saves it.
func (s *Service) Update(c Change) (View, error) {
	s.jobs.Lock()
	err := s.update(c)
	s.jobs.Unlock()
	if err != nil {
		return View{}, err
	}
	return s.View()
}

func (s *Service) update(c Change) error {
	s.mu.Lock()
	doc, state, open := s.doc, s.state, s.open
	s.mu.Unlock()
	if !open {
		return ErrClosed
	}
	if !Writable(state) {
		return ErrReadOnly
	}
	doc.Omit = slices.Clone(doc.Omit)
	if c.Omit != "" {
		host := Reduce(c.Omit)
		switch {
		case host == "":
			return ErrSite
		case slices.Contains(doc.Omit, host):
		case len(doc.Omit) >= MaxOmit:
			return ErrFull
		default:
			doc.Omit = append(doc.Omit, host)
		}
	}
	if c.Keep != "" {
		doc.Omit = slices.DeleteFunc(doc.Omit, func(h string) bool { return h == c.Keep })
	}
	if c.Enabled != nil {
		doc.Enabled = *c.Enabled
	}
	if err := Save(s.Path, doc); err != nil {
		return err
	}
	s.mu.Lock()
	s.doc, s.state = doc, StateOK
	s.mu.Unlock()
	if c.Omit != "" {
		s.forget(Reduce(c.Omit))
	}
	// The switch set to what it is tries again what did not work.
	if c.Enabled != nil {
		s.apply()
	} else {
		s.Bump()
	}
	return nil
}

// Front is the site in front of a browser process as it may be recorded: ""
// while the switch is off and for a site that is left out.
func (s *Service) Front(ctx context.Context, pid uint32, born uint64, fresh bool) string {
	s.mu.Lock()
	on := s.open && s.doc.Enabled
	s.mu.Unlock()
	if !on {
		return ""
	}
	host := s.Link.Front(ctx, pid, born, fresh)
	if host == "" || !s.records(host) {
		return ""
	}
	// Only ever the icon of the site that is being told, and after it was.
	if s.Icons != nil && s.Icons.Wants(host) {
		s.Link.Want(pid, born, host)
	}
	return host
}

// records reports that the site may be recorded now.
func (s *Service) records(host string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open && s.doc.Enabled && !Omitted(s.doc.Omit, host)
}

// TakeIcon keeps an icon that was asked for. It does not wait: the helper's
// connection goes on meanwhile.
func (s *Service) TakeIcon(host string, png []byte) {
	go s.keepIcon(host, png)
}

// keepIcon holds jobs, so that a site left out meanwhile gets no icon back.
func (s *Service) keepIcon(host string, png []byte) {
	s.jobs.Lock()
	defer s.jobs.Unlock()
	if s.Icons == nil {
		return
	}
	records := s.records(host)
	if records && s.Icons.Put(host, png) {
		s.Bump()
	}
	// A picture that is kept, or came too late, may be asked for again should
	// the site lack one later. One that could not be kept is not, on this
	// connection.
	if !records || !s.Icons.Wants(host) {
		s.Link.Again(host)
	}
}

// SiteIcons is the icons there are of these sites, as PNGs. They stay while
// the switch is off, as the history they go with does; a site that is left out
// has none.
func (s *Service) SiteIcons(hosts []string) (map[string][]byte, error) {
	s.mu.Lock()
	open, omit := s.open, slices.Clone(s.doc.Omit)
	s.mu.Unlock()
	if !open {
		return nil, ErrClosed
	}
	out := map[string][]byte{}
	for _, host := range hosts {
		if s.Icons == nil || Omitted(omit, host) {
			continue
		}
		if png := s.Icons.Get(host); png != nil {
			out[host] = png
		}
	}
	return out, nil
}

func (s *Service) forget(sites ...string) {
	if s.Icons != nil {
		s.Icons.Forget(sites...)
	}
}

func (s *Service) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}
