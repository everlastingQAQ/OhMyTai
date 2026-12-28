// Package supervisor is the background state machine (340 01-design §5). It
// alone owns the data directory lock, settings.json and categories.json, the activity Store and
// the collector Session. Every lifecycle transition runs on one loop
// goroutine; blocking work (open, stop, close) runs in helpers that report
// back, so status, pause and stop are always answered.
//
// Invariants: at most one Session; a new Session starts only after the old
// Done; the Store is closed only after Done and after every read goroutine
// has returned; the lock is released only after CloseContext returned nil
// (or no Store was ever opened); exit code 0 needs Wait()==nil and a proven
// close.
package supervisor

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/pause"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/zone"
)

// Phases (02-ipc §5.2).
const (
	Starting      = "starting"
	ConsentNeeded = "consent_needed"
	Standby       = "standby"
	Opening       = "opening"
	Recording     = "recording"
	Paused        = "paused"
	Reconfiguring = "reconfiguring"
	SourceRetry   = "source_retry"
	SourceError   = "source_error"
	StorageError  = "storage_error"
	RecoveryNeed  = "recovery_needed"
	ConfigError   = "config_error"
	Stopping      = "stopping"
)

// ErrLocked is returned by Deps.Lock when another session holds the library.
var ErrLocked = errors.New("supervisor: library locked by another session")

// Timings are the design values; tests shrink them.
type Timings struct {
	StandbyRetry, SettingsRetry time.Duration
	ReadBudget, ReadStall       time.Duration
	ReadShare                   time.Duration // of one days.read; at least one day is read
	StopReadWait, WaitStep      time.Duration
	SourceBackoff               []time.Duration
	SourceWindow                time.Duration
}

func DefaultTimings() Timings {
	return Timings{StandbyRetry: 30 * time.Second, SettingsRetry: 30 * time.Second,
		ReadBudget: time.Second, ReadStall: 2 * time.Second, ReadShare: 300 * time.Millisecond, StopReadWait: 3 * time.Second, WaitStep: 5 * time.Second,
		SourceBackoff: []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}, SourceWindow: 10 * time.Minute}
}

// Deps are injected so the whole machine runs on Linux with a synthetic
// source and a real temporary Store.
type Deps struct {
	ReadArtwork       appid.Reader
	ReadArtworkStatus func(appid.Identity, appid.Locator) (appid.Artwork, bool) // optional status-aware reader (transient flag)
	Inspect           appid.Inspect                                             // optional synthetic platform boundary
	DBPath            string
	IconsDir          string        // optional private icons/ cache directory
	UserSID           string        // Windows user SID for private icon ACL checks
	IconMaxFiles      int           // optional cap for tests (default 384)
	IconRefreshAge    time.Duration // optional lazy refresh age for tests (default 14d)
	IconPrefetchDelay time.Duration // optional debounce for background icon prefetch (default 2.5s)
	OnIconPrefetch    func()        // optional non-blocking hook called after a prefetched icon is written
	EnsureDir         func() error
	CheckStorage      func() error // under the lock before loading state or opening a database
	Lock              func() (release func() error, err error)
	Settings          *settings.Store
	NamesPath         string // empty: names.json beside the settings
	CorrectionsPath   string // empty: corrections.json beside the settings
	SuggestionsPath   string // empty: suggestions.json beside the settings
	// Website names the site in front of a browser, nil where there is no
	// link to the extension. Loaded is told whenever the files of the data
	// directory have been read, at the start and after a restore. It must not
	// block.
	Website collector.Website
	Loaded  func()
	State   settings.State
	Open    func(path string, rules activity.Rules) (*activity.Store, error)
	Start   func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error)
	Zone    *zone.Provider
	Now     func() time.Time
	// AfterFunc is time.AfterFunc; stop takes the call back.
	AfterFunc     func(d time.Duration, f func()) (stop func())
	Autostart     func(on bool) error
	ReadAutostart func() (bool, error)
	// Resume finishes a replacement of the data files that was cut short. It
	// runs under the lock before any of them is read.
	Resume func() error
	// SwapFault fails a step of a two-file save, and NamesWrite and
	// CorrectionsWrite take the place of the write of one file. Tests only.
	SwapFault        func(step string) error
	NamesWrite       func(path string, data []byte) error
	CorrectionsWrite func(path string, data []byte) error
	// SuggestionsWrite takes the place of the write of one file. Tests only.
	SuggestionsWrite func(path string, data []byte) error
	// Recover brings back a database left with its journal. It runs before
	// every Open and reports whether it did anything.
	Recover func(ctx context.Context) (bool, error)
	// ReadDay defaults to dayview.ReadDayVersioned; tests substitute a slow
	// or uncancellable read (T-R2).
	ReadDay func(ctx context.Context, st *activity.Store, date string, loc *time.Location) (dayview.Day, uint64, error)
	// ReadEarliest defaults to (*activity.Store).Earliest; tests inject
	// transient or fatal probe failures during open and write recovery.
	ReadEarliest func(ctx context.Context, st *activity.Store) (time.Time, bool, error)
	// OnChange receives every committed change, already mapped to dates by
	// the caller. It must not block.
	OnChange func(c collector.Change, storeGen uint64)
	// OnStatus receives every new status. It must not block.
	OnStatus func(Status)
	Logf     func(format string, args ...any)
	Settled  string // "first" or "update" after settling into home
	T        Timings
	// Language is the one in force at the start; SetLanguage changes it.
	Language lang.State
}

// WriteView is the anonymous write state shown to the user.
type WriteView struct {
	State       string `json:"state"`
	Class       string `json:"class,omitempty"`
	Skipped     int    `json:"skipped,omitempty"`
	OK          bool   `json:"ok"`
	Lost        int    `json:"lost"`
	Unconfirmed int    `json:"unconfirmed"`
	Pending     int    `json:"pending"`
	Committed   int    `json:"committed"`
	Full        bool   `json:"full"`
	Near        bool   `json:"near"`
	Delayed     bool   `json:"delayed"`
}

type SitesView struct {
	Enabled   bool `json:"enabled"`
	Available bool `json:"available"`
}

type UIView struct {
	WebView2 string `json:"webview2"`
}

// Status is the status.get payload (02-ipc §5.2).
type Status struct {
	StatusRev       uint64    `json:"statusRev"`
	Phase           string    `json:"phase"`
	Stop            *string   `json:"stop"`
	Code            string    `json:"code,omitempty"`
	CaptureRev      uint64    `json:"captureRev"`
	Paused          bool      `json:"paused"`
	Consent         bool      `json:"consent"`
	Apps            int       `json:"apps"`
	Tray            string    `json:"tray"`
	IPC             string    `json:"ipc"`
	Read            string    `json:"read"`
	Settings        string    `json:"settings"`
	SettingsRev     uint64    `json:"settingsRev"`
	AutostartState  string    `json:"autostartState,omitempty"`
	Zone            string    `json:"zone"`
	Sites           SitesView `json:"sites"`
	UI              UIView    `json:"ui"`
	Write           WriteView `json:"write"`
	SeenLost        int       `json:"seenLost,omitempty"`
	SeenUnconfirmed int       `json:"seenUnconfirmed,omitempty"`
	FirstDate       string    `json:"firstDate,omitempty"`
	LastExit        *string   `json:"lastExit"`
	LastLost        int       `json:"lastLost,omitempty"`
	LastUnconfirmed int       `json:"lastUnconfirmed,omitempty"`
	Unclean         bool      `json:"unclean"`
	Held            bool      `json:"held,omitempty"` // paused because a change was not saved
	// Resumes says when a timed pause ends: "18:03", "明天" or a date. Empty:
	// the pause, if any, has no end.
	Resumes string `json:"resumes,omitempty"`
	// Overdue: a timed pause has passed its end and could not be ended.
	Overdue  bool   `json:"overdue,omitempty"`
	EndsLost uint64 `json:"-"` // ends of a pause that could not be written
	Settled  string `json:"settled,omitempty"`
	StoreGen uint64 `json:"storeGen"`
	// Names says what became of names.json when it could not be used
	// (reset, newer, unread); NamesRev counts its changes.
	Names    string `json:"names,omitempty"`
	NamesRev uint64 `json:"namesRev,omitempty"`
	// Corrections says the same of corrections.json; CorrectionsRev counts its
	// changes.
	Corrections    string `json:"corrections,omitempty"`
	CorrectionsRev uint64 `json:"correctionsRev,omitempty"`
	// WebsitesRev counts changes of the website settings and of which
	// browsers are connected.
	WebsitesRev uint64 `json:"websitesRev,omitempty"`
	// Recovered: this run brought the database back after an interrupted write.
	Recovered bool `json:"recovered,omitempty"`
	// Restorable: recording is stopped on something a backup can be restored
	// over; the page offers it.
	Restorable bool `json:"restorable,omitempty"`
	// Language is the one in force, LanguageChoice what the user set.
	Language       lang.Lang   `json:"language"`
	LanguageChoice lang.Choice `json:"languageChoice,omitempty"`
}

// Result is the final outcome of Run.
type Result struct {
	Code        int
	Reason      string
	ReadStalled bool
	SystemEnd   bool
}

// ReadResult is one day.read answer.
type ReadResult struct {
	ZoneRev  uint64      `json:"zoneRev"`
	DataRev  uint64      `json:"dataRev"`
	StoreGen uint64      `json:"storeGen"`
	Day      dayview.Day `json:"day"`
	// Corrected are the stretches of the day that were corrected by hand.
	Corrected []CorrectedPart `json:"corrected,omitempty"`
}

type event struct {
	kind            string
	gen             uint64
	store           *activity.Store
	sess            *collector.Session
	earliest        time.Time
	hasEarliest     bool
	earliestUnknown bool
	err             error
	werr            error // close/wait detail
	next            string
	cmd             func()
	grant           *pendingGrant
	recovered       bool
	done            chan<- error // Exclusive's caller
}

// Supervisor is the background state machine.
type Supervisor struct {
	d Deps

	mu              sync.Mutex
	st              Status
	set             settings.Settings
	settingsReady   bool // current preparation published a snapshot under the library lock
	catalog         *registry
	names           namesState
	sug             suggestState
	corr            correctionsState
	art             *artCache
	icons           *iconStore
	prefetch        *iconPrefetcher
	discoveries     chan struct{}
	store           *activity.Store
	sess            *collector.Session
	earliest        time.Time // cached earliest foreground start_s (UTC) for current store
	hasEarliest     bool
	earliestUnknown bool // open-time Earliest probe hit a transient error; retry on next commit
	gate            *readGate
	gen             uint64
	release         func() error
	lockHeld        bool
	storageUnsafe   bool // fail closed while a path check runs or after it fails
	markerOwned     bool // prior evidence is untouched until prepare succeeds
	marker          settings.RunMarker
	holding         bool       // the run marker is, or should be, held (lastrun.go)
	end             *pause.End // of the timed pause (pause.go); nil: none
	alarm           func()     // stops the timer set for it
	reminder        pause.Reminder
	unclean         bool
	unsaved         bool
	stopReq         bool
	life            context.Context // every collector inherits this cancellation, including in-flight Start
	cancel          context.CancelFunc
	closeFailed     bool // sticky across *all* failed close paths
	stopBegan       chan struct{}
	stopOnce        sync.Once
	busyOp          string // "", "prepare", "open", "close" — a helper owns the resources
	retryFrom       string // "start" or "open"
	srcFails        []time.Time
	readStall       bool
	observed        <-chan struct{}
	totals          writeTotals
	sourceFailed    bool
	writeFailed     bool // a write failure was seen; exit reports it (README §2)
	endSession      bool // WM_ENDSESSION: shorter read wait
	exitMu          sync.Mutex
	exitFinal       bool          // the final last-exit has been written
	finished        chan struct{} // closed when stopSequence has returned

	events chan event
	words  atomic.Uint32 // the language in force (language.go)
}

// New prepares a supervisor. Run starts it.
func New(d Deps) *Supervisor {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.AfterFunc == nil {
		d.AfterFunc = func(d time.Duration, f func()) func() {
			t := time.AfterFunc(d, f)
			return func() { t.Stop() }
		}
	}
	if d.ReadDay == nil {
		d.ReadDay = dayview.ReadDayVersioned
	}
	if d.ReadEarliest == nil {
		d.ReadEarliest = func(ctx context.Context, st *activity.Store) (time.Time, bool, error) {
			return st.Earliest(ctx)
		}
	}
	if d.Logf == nil {
		d.Logf = func(string, ...any) {}
	}
	if d.T.WaitStep == 0 {
		d.T = DefaultTimings()
	}
	var art *artCache
	if d.ReadArtworkStatus != nil {
		art = newArtCacheWithStatus(d.ReadArtworkStatus)
	} else {
		art = newArtCache(d.ReadArtwork)
	}
	s := &Supervisor{
		d:           guarded(d),
		art:         art,
		icons:       newIconStore(d.IconsDir, d.UserSID, d.IconMaxFiles, d.IconRefreshAge, d.Now),
		discoveries: make(chan struct{}, 1),
		stopBegan:   make(chan struct{}),
		events:      make(chan event, 16),
		finished:    make(chan struct{}),
	}
	s.prefetch = newIconPrefetcher(s, d.IconPrefetchDelay, d.Now)
	s.life, s.cancel = context.WithCancel(context.Background())
	s.st = Status{Phase: Starting, Tray: "starting", IPC: "ok", Read: "ok", Settings: "ok", Zone: "ok", UI: UIView{WebView2: "unknown"}, Write: WriteView{State: "none", OK: true}}
	if d.Settled == "first" || d.Settled == "update" {
		s.st.Settled = d.Settled
	}
	if d.Zone != nil && d.Zone.Fallback() {
		s.st.Zone = "fallback"
	}
	s.st.StatusRev = 1
	s.words.Store(uint32(d.Language.Language))
	s.st.Language, s.st.LanguageChoice = d.Language.Language, d.Language.Choice
	if d.Zone != nil {
		d.Zone.OnChange(func(uint64) { s.zoneChanged() })
	}
	return s
}

// Status returns the current status snapshot.
func (s *Supervisor) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

// SetAux lets the composition root update tray, ipc, ui and zone fields.
func (s *Supervisor) SetAux(f func(*Status)) {
	s.mu.Lock()
	before := s.st
	f(&s.st)
	changed := before.Tray != s.st.Tray || before.IPC != s.st.IPC || before.UI != s.st.UI || before.Zone != s.st.Zone ||
		before.WebsitesRev != s.st.WebsitesRev
	if changed {
		s.bumpLocked()
	}
	st := s.st
	s.mu.Unlock()
	if changed {
		s.emit(st)
	}
}

// update mutates status under the lock and publishes it.
func (s *Supervisor) update(f func(*Status)) {
	s.mu.Lock()
	step := s.st.Stop
	f(&s.st)
	if !s.st.Paused {
		s.st.Resumes = ""
	}
	// A command that entered before Stop may still be saving a file. It
	// can publish counts but must never take the host out of stopping.
	if s.stopReq && s.st.Phase != Stopping {
		s.st.Phase, s.st.Code, s.st.Stop = Stopping, "", step
	}
	s.bumpLocked()
	st := s.st
	s.mu.Unlock()
	s.emit(st)
}

func (s *Supervisor) bumpLocked() {
	s.st.StatusRev++
	s.st.SettingsRev = 0
	if s.settingsReady {
		s.st.SettingsRev = s.set.Rev
	}
	s.st.Restorable = (s.st.Phase == RecoveryNeed || s.st.Phase == StorageError) && Restorable(s.st.Phase, s.st.Code) &&
		s.settingsReady && !s.unsaved && !s.closeFailed
}

func (s *Supervisor) emit(st Status) {
	if s.d.OnStatus != nil {
		s.d.OnStatus(st)
	}
}

func (s *Supervisor) setPhase(phase, code string) {
	s.update(func(st *Status) {
		st.Phase, st.Code = phase, code
		if phase != Stopping {
			st.Stop = nil
		}
	})
}

func (s *Supervisor) post(e event) {
	select {
	case s.events <- e:
	case <-s.finished:
	}
}

// Run executes until a stop has fully completed and returns the outcome.
func (s *Supervisor) Run() Result {
	s.prefetch.start(s.stopBegan)
	s.startup()
	for {
		select {
		case e := <-s.events:
			s.handle(e)
		case <-s.discoveries:
			s.flushDiscoveries()
		case <-s.stopBegan:
			s.disarm()
			r := s.stopSequence()
			close(s.finished)
			return r
		}
	}
}

// Stop requests the normal exit (tray, native window, session end). It
// returns at once; Run returns the result. Idempotent.
func (s *Supervisor) Stop() {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		s.stopReq = true
		s.cancel()
		s.art.clear()
		s.icons.bump()
		s.prefetch.reset()
		if s.sess != nil {
			_ = s.sess.StopContext(s.life)
		}
		s.st.Phase, s.st.Code = Stopping, ""
		reads := "reads"
		s.st.Stop = &reads
		if s.gate != nil {
			s.gate.close()
		}
		s.bumpLocked()
		st := s.st
		s.mu.Unlock()
		close(s.stopBegan)
		s.emit(st)
	})
}

// EndSession handles WM_ENDSESSION(TRUE) (340 §6.5): it starts the same
// stop with a 0.5 s read wait and waits at most budget. If the stop has not
// finished by then it records write_pending or released_pending, best
// effort, without closing anything early; the run marker stays, so the next
// start says so. A later normal finish overwrites that record.
func (s *Supervisor) EndSession(budget time.Duration) {
	deadline := time.Now().Add(budget)
	s.mu.Lock()
	s.endSession = true
	s.mu.Unlock()
	s.Stop()
	// Reserve part of this same budget for best-effort reporting. The
	// message thread never waits on the file operation or its mutex.
	reserve := min(budget/4, 250*time.Millisecond)
	timer := time.NewTimer(time.Until(deadline) - reserve)
	defer timer.Stop()
	select {
	case <-s.finished:
		return
	case <-timer.C:
	}
	if time.Until(deadline) <= 0 {
		return
	}
	go s.savePending()
	timer.Reset(time.Until(deadline))
	select {
	case <-s.finished:
	case <-timer.C:
	}
}

func (s *Supervisor) savePending() {
	s.exitMu.Lock()
	defer s.exitMu.Unlock()
	if s.exitFinal {
		return
	}
	s.mu.Lock()
	owned, st, held := s.lockHeld && s.markerOwned && !s.storageUnsafe, s.st, s.holding
	s.mu.Unlock()
	if !owned {
		return
	}
	reason := "write_pending"
	if st.Stop != nil && (*st.Stop == "releasing" || *st.Stop == "closing" || *st.Stop == "done") {
		reason = "released_pending"
	}
	_ = s.d.State.WriteLastExit(s.exitRecord(Result{Code: -1, Reason: reason}, held))
}

// Finished is closed when the stop sequence has fully returned.
func (s *Supervisor) Finished() <-chan struct{} { return s.finished }

// StopBegan is closed once Stop was requested.
func (s *Supervisor) StopBegan() <-chan struct{} { return s.stopBegan }

func (s *Supervisor) handle(e event) {
	switch e.kind {
	case "cmd":
		if s.life.Err() == nil {
			e.cmd()
		}
	case "prepared":
		s.onPrepared(e)
	case "opened":
		s.onOpened(e)
	case "session-done":
		s.onSessionDone(e)
	case "closed":
		s.onClosed(e)
	case "restarted":
		s.onRestarted(e)
	case "swapped":
		s.onSwapped(e)
	case "standby-retry":
		s.mu.Lock()
		ph := s.st.Phase
		s.mu.Unlock()
		if ph == Standby {
			s.startup()
		}
	case "source-retry":
		s.mu.Lock()
		ok := s.st.Phase == SourceRetry && e.gen == s.gen && s.busyOp == ""
		s.mu.Unlock()
		if ok {
			s.restartSession()
		}
	case "settings-retry":
		if s.life.Err() == nil {
			s.retrySave()
		}
	case "pause-check":
		if s.life.Err() == nil {
			s.checkPause()
		}
	}
}

func (s *Supervisor) after(d time.Duration, e event) {
	go func() {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-timer.C:
			select {
			case s.events <- e:
			case <-s.stopBegan:
			}
		case <-s.stopBegan:
		}
	}()
}

// ---------- startup (340 §4.2 steps 7-14) ----------

// Claim ownership and advance statusRev before launching a helper. The
// loop (also during stop) consumes its single completion before proceeding.
func (s *Supervisor) beginOp(kind, phase string) bool {
	s.mu.Lock()
	if s.stopReq || s.busyOp != "" || (s.closeFailed && kind != "close") {
		s.mu.Unlock()
		return false
	}
	s.busyOp = kind
	if kind == "prepare" {
		// Keep the private copy for rollback, never serve it during a reload.
		s.settingsReady = false
	}
	s.st.Phase, s.st.Code = phase, ""
	s.bumpLocked()
	st := s.st
	s.mu.Unlock()
	s.emit(st)
	return true
}

func (s *Supervisor) startup() {
	if !s.beginOp("prepare", Starting) {
		return
	}
	go func() {
		code, err := s.prepare()
		s.post(event{kind: "prepared", next: code, err: err})
	}()
}

func (s *Supervisor) onPrepared(e event) {
	s.mu.Lock()
	s.busyOp = ""
	stopping := s.stopReq
	s.retryFrom = "start"
	s.mu.Unlock()
	if stopping {
		return
	}
	switch {
	case errors.Is(e.err, ErrLocked):
		s.setPhase(Standby, "")
		s.after(s.d.T.StandbyRetry, event{kind: "standby-retry"})
	case e.err != nil:
		s.setPhase(StorageError, e.next)
	default:
		s.afterSettings()
	}
}

// Revalidate every time a database may open. If the check fails after
// a previous session, leave its marker and do not write into an unknown tree.
func (s *Supervisor) checkStorage() error {
	if s.d.CheckStorage == nil {
		return nil
	}
	s.mu.Lock()
	s.storageUnsafe = true
	s.mu.Unlock()
	if s.d.CheckStorage() != nil {
		return errUnsafeStorage
	}
	s.mu.Lock()
	s.storageUnsafe = false
	s.mu.Unlock()
	return nil
}

// prepare does the blocking steps: data dir, lock, settings, run marker.
// On error it returns a fixed code.
func (s *Supervisor) prepare() (string, error) {
	if err := s.life.Err(); err != nil {
		return "", err
	}
	if s.d.EnsureDir != nil {
		if err := s.d.EnsureDir(); err != nil {
			return "datadir", err
		}
	}
	s.mu.Lock()
	held := s.lockHeld
	s.mu.Unlock()
	if err := s.life.Err(); err != nil {
		return "", err
	}
	if !held {
		rel, err := s.d.Lock()
		if err != nil {
			if errors.Is(err, ErrLocked) {
				return "", ErrLocked
			}
			return "lock", err
		}
		s.mu.Lock()
		s.release, s.lockHeld = rel, true
		s.mu.Unlock()
	}
	if err := s.life.Err(); err != nil {
		return "", err
	}
	if err := s.checkStorage(); err != nil {
		return "datadir", err
	}
	if err := s.resume(); err != nil {
		return "swap", err
	}
	if err := s.life.Err(); err != nil {
		return "", err
	}
	// A canceled first grant can coincide with a failed access check.
	// Once the tree is safe, persist the rollback before reading that
	// unaccepted preference back from disk or considering a new grant.
	s.mu.Lock()
	restore := s.markerOwned && s.unsaved
	previous := s.set.Clone()
	s.mu.Unlock()
	if restore {
		if _, err := s.save(previous); err != nil {
			return "settings_io", err
		}
		s.clearUnsaved()
	}
	// Read the previous run before touching preferences. Even a clean exit
	// from a load failure must preserve its marker and last-exit verbatim.
	last := readLastRun(s.d.State)
	lr, err := s.d.Settings.Load()
	if err != nil {
		return "settings_io", err
	}
	// Consent without any exit record is a run that never finished.
	unclean := last.unproven || (last.exit == nil && lr.Settings.Consent.Granted)
	if lr.BadCategories != "" {
		s.d.Logf("categories file damaged and kept aside; the built-in ones apply")
	}
	if err := s.life.Err(); err != nil {
		return "", err
	}
	run, code, err := s.beginRun(last, &lr)
	if err != nil {
		return code, err
	}
	s.loadNames()
	s.loadCorrections()
	s.loadSuggestions()
	s.loaded()
	auto := s.autostartState(lr.Settings.Autostart)
	end := s.loadEnd(lr.Settings, last.unsaved)
	s.update(func(st *Status) {
		s.end, st.Overdue = end, false
		s.markerOwned, s.marker = true, run.marker
		s.set = lr.Settings
		s.settingsReady = true
		s.unclean = unclean
		if lr.Reset {
			st.Settings = "reset"
		}
		st.AutostartState = auto
		st.Unclean, st.Held = unclean, run.forced
		if exit := last.exit; exit != nil {
			reason := exit.Reason
			st.LastExit = &reason
			st.LastLost, st.LastUnconfirmed = exit.Lost, exit.Unconfirmed
		}
		s.applySettingsLocked(st, lr.Settings)
		st.Resumes = s.resumesLocked()
	})
	if stale := disallowedIconKeys(settings.Settings{}, lr.Settings); len(stale) > 0 {
		s.icons.delete(stale...)
		s.prefetch.reset()
	}
	return "", nil
}

func (s *Supervisor) loaded() {
	if s.d.Loaded != nil {
		s.d.Loaded()
	}
}

func (s *Supervisor) applySettingsLocked(st *Status, set settings.Settings) {
	st.Consent = set.Consent.Granted
	st.Apps = len(set.Apps)
	st.Paused = set.Paused
	st.Sites = SitesView{Enabled: false, Available: false}
	st.FirstDate = s.firstDateLocked(set)
}

func (s *Supervisor) firstDateLocked(set settings.Settings) string {
	if !set.Consent.Granted || s.d.Zone == nil {
		return ""
	}
	loc, _ := s.d.Zone.Current()
	var first string
	if set.Consent.At != "" {
		if at, err := time.Parse(time.RFC3339, set.Consent.At); err == nil {
			if d, err := dayview.Today(at, loc); err == nil {
				first = d
			}
		}
	}
	if s.hasEarliest {
		if d, err := dayview.Today(s.earliest, loc); err == nil && (first == "" || d < first) {
			first = d
		}
	}
	return first
}

// noteEarliest monotonically records an earlier foreground observation for
// store generation gen and publishes status.changed if FirstDate moves earlier.
func (s *Supervisor) noteEarliest(gen uint64, at time.Time) {
	s.recordEarliest(gen, at, true, false)
}

// recordEarliest updates the cached earliest timestamp for store generation gen.
// When resolved is true, the global Earliest query succeeded so earliestUnknown
// is cleared even if no foreground row existed yet.
func (s *Supervisor) recordEarliest(gen uint64, at time.Time, has, resolved bool) {
	if has && at.IsZero() {
		has = false
	}
	if has {
		at = at.UTC()
	}
	s.mu.Lock()
	if s.stopReq || gen != s.gen || s.store == nil {
		s.mu.Unlock()
		return
	}
	if resolved {
		s.earliestUnknown = false
	}
	if has && (!s.hasEarliest || at.Before(s.earliest)) {
		s.earliest, s.hasEarliest = at, true
	}
	first := s.firstDateLocked(s.set)
	if s.st.FirstDate == first {
		s.mu.Unlock()
		return
	}
	s.st.FirstDate = first
	s.bumpLocked()
	st := s.st
	s.mu.Unlock()
	s.emit(st)
}

// Date boundaries and the first available local day must follow the same
// location as day.read. Mapping failures leave the old location in effect.
func (s *Supervisor) zoneChanged() {
	s.recheck() // a pause until tomorrow ends by the new clock
	s.mu.Lock()
	state := "ok"
	if s.d.Zone.Fallback() {
		state = "fallback"
	}
	first := s.firstDateLocked(s.set)
	if s.stopReq || (s.st.Zone == state && s.st.FirstDate == first) {
		s.mu.Unlock()
		return
	}
	s.st.Zone, s.st.FirstDate = state, first
	s.bumpLocked()
	st := s.st
	s.mu.Unlock()
	s.emit(st)
}

// afterSettings runs on the loop: consent gate, then open.
func (s *Supervisor) afterSettings() {
	s.mu.Lock()
	set := s.set
	s.mu.Unlock()
	if !set.Authorized() {
		s.setPhase(ConsentNeeded, "")
		return
	}
	s.beginOpen(nil)
}

// beginOpen is reachable only after the run marker is durable. This
// includes the very first consent, before saving an unpaused preference.
func (s *Supervisor) beginOpen(grant *pendingGrant) bool {
	// A failed session can only be reopened with a still-current grant.
	s.mu.Lock()
	allowed := s.set.Authorized()
	s.mu.Unlock()
	if grant == nil && !allowed {
		s.setPhase(ConsentNeeded, "")
		return false
	}
	if !s.beginOp("open", Opening) {
		return false
	}
	s.mu.Lock()
	set := s.set.Clone()
	s.retryFrom = "open"
	s.mu.Unlock()
	if grant != nil {
		set = grant.saved
		set.Paused = true // release admission only at the final live check
	}
	catalog := newRegistry(set, s.d.Inspect, s.discoveries)
	catalog.language = s.language
	if s.prefetch != nil {
		catalog.onLocate = s.prefetch.enqueue
	}
	s.mu.Lock()
	s.catalog = catalog
	s.mu.Unlock()
	rules, cfg := rulesFor(set), catalog.config(set.Paused)
	cfg.Website = s.d.Website
	go func() {
		e := event{kind: "opened", grant: grant}
		defer func() { s.post(e) }()
		revoked := func() bool { return s.life.Err() != nil || (grant != nil && grant.control.expired() != nil) }
		if revoked() {
			e.err = context.Canceled
			return
		}
		if e.err = s.checkStorage(); e.err != nil {
			return
		}
		if revoked() {
			e.err = context.Canceled
			return
		}
		if s.d.Recover != nil {
			recovered, err := s.d.Recover(s.life)
			if err != nil {
				// Only what is in the files says they cannot be read.
				why := errUnrepaired
				if errors.Is(err, activity.ErrIncompatible) {
					why = activity.ErrRecoveryNeeded
				}
				e.err = s.asNewer(fmt.Errorf("%w: %w", why, err))
				return
			}
			e.recovered = recovered
		}
		st, err := s.d.Open(s.d.DBPath, rules)
		if err != nil {
			e.err = s.asNewer(err)
			return
		}
		if revoked() {
			e.err = context.Canceled
		} else {
			if st != nil {
				t, ok, err := s.d.ReadEarliest(s.life, st)
				switch {
				case err == nil:
					e.earliest, e.hasEarliest = t, ok
				case revoked() || errors.Is(err, context.Canceled) || isFatalEarliestErr(err):
					e.err = err
				default:
					// Transient probe errors (e.g. ErrBusy, transient ErrStorage)
					// fall back to consent.at instead of blocking startup, and
					// self-heal on the next committed write or store reopen.
					e.earliestUnknown = true
					s.d.Logf("earliest_probe_deferred code=%s", earliestErrCode(err))
				}
			}
			if e.err == nil {
				e.sess, e.err = s.d.Start(s.life, st, cfg)
			}
		}
		if e.err != nil {
			e.werr = closeStore(st, s.d.T.WaitStep)
			return
		}
		e.store = st
	}()
	return true
}

func categoryOf(c string) activity.Category {
	switch c {
	case "Work":
		return activity.Work
	case "Study":
		return activity.Study
	case "Communication":
		return activity.Communication
	case "Entertainment":
		return activity.Entertainment
	}
	return activity.Other
}

func (s *Supervisor) onOpened(e event) {
	defer s.flushDiscoveries()
	var revoked *ipc.Error
	if grant := e.grant; grant != nil {
		defer func() { grant.done <- revoked }()
		s.mu.Lock()
		revoked = grant.control.expired()
		if revoked == nil {
			if e.sess != nil {
				e.sess.Resume()
			}
			s.set = grant.saved
			s.set.Paused = false // accepted: now it is "record"
			s.unclean = false
			s.applySettingsLocked(&s.st, s.set)
			s.st.Unclean = false
			s.st.Settings = "ok"
			s.bumpLocked()
		}
		s.mu.Unlock()
		if revoked != nil {
			stopAdmission(e.sess)
			s.rollback(grant.saved.Rev)
		} else {
			s.saveAccepted()
		}
	}
	s.mu.Lock()
	s.busyOp = ""
	stopping := s.stopReq
	if e.werr != nil || errors.Is(e.err, activity.ErrCloseFailed) {
		s.closeFailed = true
	}
	failed := s.closeFailed
	s.mu.Unlock()
	if e.err != nil {
		code, phase := openFailure(e.err)
		// The files a replacement leaves behind are read again from the start.
		unfinished := errors.Is(e.err, errUnfinished)
		if unfinished {
			s.mu.Lock()
			s.retryFrom = "start"
			s.mu.Unlock()
		}
		if revoked != nil {
			if errors.Is(e.err, errUnsafeStorage) {
				s.mu.Lock()
				s.retryFrom = "start"
				s.mu.Unlock()
			} else {
				code, phase = "", ConsentNeeded
			}
		}
		if failed {
			code, phase = "close_failed", StorageError
		}
		if !stopping {
			s.setPhase(phase, code)
		}
		return
	}
	s.correct(e.store) // before anything can read it
	s.mu.Lock()
	s.gen++
	gen := s.gen
	s.store, s.sess = e.store, e.sess
	s.earliest, s.hasEarliest, s.earliestUnknown = e.earliest, e.hasEarliest, e.earliestUnknown
	s.gate = newGate(s.d.T.ReadBudget, s.d.T.ReadStall, func(on bool) { s.readStalled(gen, on) })
	stopping = s.stopReq
	if stopping {
		s.gate.close()
	}
	paused := s.set.Paused
	s.mu.Unlock()
	if stopping || revoked != nil {
		s.watch(gen, e.sess)
		if stopping {
			return
		}
		s.closeAsync("consent_needed")
		return
	}
	s.update(func(st *Status) {
		st.StoreGen = gen
		st.Recovered = st.Recovered || e.recovered
		st.Paused = paused
		st.FirstDate = s.firstDateLocked(s.set)
		st.Phase, st.Code = Recording, ""
		if paused {
			st.Phase = Paused
		}
		st.Write = s.totals.view(collector.WriteState{State: "ok"}, time.Now())
	})
	s.watch(gen, e.sess)
	s.checkPause()
}

var errUnsafeStorage = errors.New("storage access unverified")

// errUnrepaired: an interrupted database could not be recovered just now, for
// a reason that is not in its files.
var errUnrepaired = errors.New("supervisor: recovery could not run")

// asNewer tells a database a later version wrote from a damaged one: it is not
// to be replaced.
func (s *Supervisor) asNewer(err error) error {
	if !errors.Is(err, errUnfinished) && activity.Newer(s.d.DBPath) {
		return fmt.Errorf("%w: %w", activity.ErrNewer, err)
	}
	return err
}

func isFatalEarliestErr(err error) bool {
	return errors.Is(err, activity.ErrIncompatible) ||
		errors.Is(err, activity.ErrRecoveryNeeded) ||
		errors.Is(err, activity.ErrReplaced) ||
		errors.Is(err, activity.ErrUntrusted) ||
		errors.Is(err, activity.ErrPermanent) ||
		errors.Is(err, activity.ErrClosed) ||
		errors.Is(err, activity.ErrCloseFailed) ||
		errors.Is(err, activity.ErrFull)
}

func earliestErrCode(err error) string {
	switch {
	case errors.Is(err, activity.ErrBusy):
		return "busy"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "storage"
	}
}

func openFailure(err error) (code, phase string) {
	switch {
	case errors.Is(err, errUnsafeStorage):
		return "datadir", StorageError
	case errors.Is(err, errUnfinished):
		return "swap", StorageError
	case errors.Is(err, activity.ErrNewer):
		return "newer", RecoveryNeed
	case errors.Is(err, errUnrepaired):
		return "repair", RecoveryNeed
	case errors.Is(err, activity.ErrIncompatible), errors.Is(err, activity.ErrRecoveryNeeded):
		return "recovery_needed", RecoveryNeed
	case errors.Is(err, activity.ErrReplaced):
		return "replaced", RecoveryNeed
	case errors.Is(err, collector.ErrConfig), errors.Is(err, activity.ErrRules):
		return "config", ConfigError
	case errors.Is(err, collector.ErrPlatform):
		return "platform", SourceError
	case errors.Is(err, activity.ErrFull):
		return "disk_full", StorageError
	case errors.Is(err, collector.ErrWrite), errors.Is(err, activity.ErrUntrusted):
		return "write", StorageError
	}
	return "storage", StorageError
}

func (s *Supervisor) readStalled(gen uint64, on bool) {
	s.mu.Lock()
	if gen != s.gen {
		s.mu.Unlock()
		return
	}
	if on {
		s.readStall = true
	}
	val := "ok"
	if on {
		val = "stalled"
	}
	if s.st.Read == val {
		s.mu.Unlock()
		return
	}
	s.st.Read = val
	s.bumpLocked()
	st := s.st
	s.mu.Unlock()
	s.emit(st)
}

// onSessionDone handles a session that ended by itself (not by our stop).
func (s *Supervisor) onSessionDone(e event) {
	s.mu.Lock()
	if e.gen != s.gen || s.sess != e.sess || s.stopReq || s.busyOp != "" {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	err := e.sess.Wait()
	switch {
	case errors.Is(err, collector.ErrSource) || err == nil:
		// Store stays open; only the Session is rebuilt after backoff.
		s.mu.Lock()
		now := s.d.Now()
		keep := s.srcFails[:0]
		for _, t := range s.srcFails {
			if now.Sub(t) < s.d.T.SourceWindow {
				keep = append(keep, t)
			}
		}
		s.srcFails = append(keep, now)
		n := len(s.srcFails)
		s.sess = nil
		gen := s.gen
		s.mu.Unlock()
		s.prefetch.reset()
		if n > len(s.d.T.SourceBackoff) {
			s.setPhase(SourceError, "source")
			return
		}
		s.setPhase(SourceRetry, "source")
		s.after(s.d.T.SourceBackoff[n-1], event{kind: "source-retry", gen: gen})
	default:
		// ErrWrite: close the Store after Done and all reads, then show it.
		s.closeAsync("storage_error")
	}
}

// restartSession starts a new Session on the open Store (source_retry).
func (s *Supervisor) restartSession() {
	if !s.beginOp("open", SourceRetry) {
		return
	}
	s.mu.Lock()
	st := s.store
	set := s.set.Clone()
	s.mu.Unlock()
	cfg := s.catalog.config(set.Paused)
	cfg.Website = s.d.Website
	go func() {
		var sess *collector.Session
		err := s.life.Err()
		if err == nil {
			sess, err = s.d.Start(s.life, st, cfg)
		}
		s.post(event{kind: "restarted", sess: sess, err: err})
	}()
}

func (s *Supervisor) onRestarted(e event) {
	defer s.flushDiscoveries()
	s.mu.Lock()
	s.busyOp = ""
	stopping := s.stopReq
	if errors.Is(e.err, activity.ErrCloseFailed) {
		s.closeFailed = true
	}
	if e.err == nil {
		s.sess = e.sess
	}
	gen := s.gen
	paused := s.set.Paused
	s.mu.Unlock()
	if e.err != nil {
		if !stopping {
			s.closeAsync("storage_error")
		}
		return
	}
	if !stopping {
		s.update(func(st *Status) {
			st.Write = s.totals.view(collector.WriteState{State: "ok"}, time.Now())
			st.Phase, st.Code = Recording, ""
			if paused {
				st.Phase = Paused
			}
		})
	}
	s.watch(gen, e.sess)
	if !stopping {
		s.checkPause()
	}
}

// closeAsync stops the current Session (if any), waits Done and all reads,
// closes the Store and then moves to next: "reopen" or "storage_error".
func (s *Supervisor) closeAsync(next string) {
	if !s.beginOp("close", Reconfiguring) {
		return
	}
	s.mu.Lock()
	sess, st, g, gen, observed := s.sess, s.store, s.gate, s.gen, s.observed
	s.mu.Unlock()
	go func() {
		werr, cerr := shutdown(sess, st, g, s.d.T, nil, observed)
		s.post(event{kind: "closed", gen: gen, err: werr, werr: cerr, next: next})
	}()
}

func (s *Supervisor) onClosed(e event) {
	s.mu.Lock()
	s.busyOp = ""
	stopping := s.stopReq
	s.store, s.sess, s.gate, s.observed = nil, nil, nil, nil
	s.earliest, s.hasEarliest, s.earliestUnknown = time.Time{}, false, false
	if e.werr != nil {
		s.closeFailed = true
	}
	failed := s.closeFailed
	if errors.Is(e.err, collector.ErrWrite) {
		e.next = "storage_error"
	}
	s.mu.Unlock()
	s.flushDiscoveries()
	s.mu.Lock()
	s.catalog = nil
	s.mu.Unlock()
	s.art.clear()
	s.icons.bump()
	s.prefetch.reset()
	if stopping {
		return
	}
	setClosedPhase := func(phase, code string) {
		s.update(func(st *Status) {
			st.Phase, st.Code = phase, code
			st.Stop = nil
			st.FirstDate = s.firstDateLocked(s.set)
		})
	}
	if failed {
		// Close not proven: never reopen or hand over the lock in-process.
		setClosedPhase(StorageError, "close_failed")
		return
	}
	switch e.next {
	case "consent_needed":
		setClosedPhase(ConsentNeeded, "")
	case "reopen":
		s.beginOpen(nil)
	case "swap":
		setClosedPhase(StorageError, "swap")
	default:
		code := "write"
		if errors.Is(e.err, collector.ErrSource) || e.err == nil {
			code = "storage"
		}
		s.mu.Lock()
		s.retryFrom = "open"
		s.mu.Unlock()
		setClosedPhase(StorageError, code)
	}
}

func stopAdmission(sess *collector.Session) {
	if sess == nil {
		return
	}
	expired, cancel := context.WithCancel(context.Background())
	cancel()
	_ = sess.StopContext(expired)
}

// shutdown is the shared drain: stop admission, refuse and cancel reads,
// wait for the final write result, wait Done, wait every read, then close
// until proven. progress reports sub-steps. It never gives up waiting.
func shutdown(sess *collector.Session, st *activity.Store, g *readGate, t Timings, progress func(string), observed <-chan struct{}) (werr, cerr error) {
	if progress == nil {
		progress = func(string) {}
	}
	stopAdmission(sess)
	if g != nil {
		g.close()
		progress("reads")
		if !g.idle(t.StopReadWait) {
			progress("read_stalled")
		}
	}
	if sess != nil {
		progress("saving")
		for {
			ctx, c := context.WithTimeout(context.Background(), t.WaitStep)
			err := sess.WaitWrites(ctx)
			c()
			if errors.Is(err, context.DeadlineExceeded) {
				continue
			}
			if err != nil {
				progress("failed")
			}
			break
		}
		progress("releasing")
		for {
			ctx, c := context.WithTimeout(context.Background(), t.WaitStep)
			err := sess.WaitContext(ctx)
			c()
			if errors.Is(err, context.DeadlineExceeded) {
				continue
			}
			break
		}
		werr = sess.Wait()
		<-observed
	}
	if g != nil {
		g.wait() // every read has actually returned
	}
	if st != nil {
		progress("closing")
		cerr = closeStore(st, t.WaitStep)
	}
	return werr, cerr
}

// closeStore retries CloseContext until it is nil or ErrCloseFailed.
func closeStore(st *activity.Store, step time.Duration) error {
	for {
		ctx, c := context.WithTimeout(context.Background(), step)
		err := st.CloseContext(ctx)
		c()
		switch {
		case err == nil:
			return nil
		case errors.Is(err, activity.ErrBusy), errors.Is(err, context.DeadlineExceeded):
			continue
		default:
			return err
		}
	}
}
