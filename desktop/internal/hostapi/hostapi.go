// Package hostapi implements the pipe methods on top of the supervisor and
// fans out events to connected ui clients. The phase permission table is
// 02-ipc §5.1 with the M1 settings.get erratum below.
package hostapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/csvexport"
	"ohmytai/desktop/internal/dataops"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/pause"
	"ohmytai/desktop/internal/strictjson"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/websites"
	"ohmytai/desktop/internal/zone"
)

// All is every phase, starting included.
var All = []string{supervisor.Starting, supervisor.ConsentNeeded, supervisor.Standby, supervisor.Opening, supervisor.Recording,
	supervisor.Paused, supervisor.Reconfiguring, supervisor.SourceRetry, supervisor.SourceError, supervisor.StorageError,
	supervisor.RecoveryNeed, supervisor.ConfigError, supervisor.Stopping}

type rule struct {
	roles   []string
	phases  []string
	timeout time.Duration
}

// Roles are those that may call the method.
func (r rule) Roles() []string { return r.roles }

func except(skip ...string) []string {
	var out []string
	for _, p := range All {
		if !slices.Contains(skip, p) {
			out = append(out, p)
		}
	}
	return out
}

// Table is the permission table. A method not listed is bad_request.
// M1 §5.1 erratum: settings.get requires a current snapshot and is always
// denied in starting and standby. In storage_error, SettingsGet
// distinguishes a failed load from a database failure after a valid load.
var Table = map[string]rule{
	"status.get":      {[]string{ipc.RoleUI, ipc.RoleActivate}, All, time.Second},
	"zone.get":        {[]string{ipc.RoleUI}, All, time.Second},
	"ui.show":         {[]string{ipc.RoleActivate}, All, 2 * time.Second},
	"ui.ready":        {[]string{ipc.RoleUI}, All, time.Second},
	"ui.status":       {[]string{ipc.RoleUI}, All, time.Second},
	"ui.leaving":      {[]string{ipc.RoleUI}, All, time.Second},
	"consent.grant":   {[]string{ipc.RoleUI}, []string{supervisor.ConsentNeeded}, 2 * time.Second},
	"settings.get":    {[]string{ipc.RoleUI}, except(supervisor.Starting, supervisor.Standby), time.Second},
	"apps.describe":   {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused}, 2 * time.Second},
	"settings.update": {[]string{ipc.RoleUI}, []string{supervisor.ConsentNeeded, supervisor.Recording, supervisor.Paused, supervisor.ConfigError}, 3 * time.Second},
	"day.read":        {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused, supervisor.SourceRetry, supervisor.SourceError}, 2 * time.Second},
	"days.read":       {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused, supervisor.SourceRetry, supervisor.SourceError}, 2 * time.Second},
	// names.read may pass over all history, a piece at a time.
	"names.read":   {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused, supervisor.SourceRetry, supervisor.SourceError}, 20 * time.Second},
	"names.update": {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused}, 3 * time.Second},
	// suggestions.read may pass over all history, as names.read.
	"suggestions.read": {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused, supervisor.SourceRetry, supervisor.SourceError}, 20 * time.Second},
	"corrections.read": {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused, supervisor.SourceRetry, supervisor.SourceError}, 2 * time.Second},
	// Giving time to an app may have to pass over all history, as names.read.
	"corrections.update": {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused}, 20 * time.Second},
	"capture.setPaused":  {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused}, 2 * time.Second},
	"notice.dismiss":     {[]string{ipc.RoleUI}, except(supervisor.Starting, supervisor.Standby, supervisor.Stopping), time.Second},
	"phase.retry":        {[]string{ipc.RoleUI}, []string{supervisor.SourceError, supervisor.StorageError, supervisor.RecoveryNeed, supervisor.ConfigError}, time.Second},
	"websites.get":       {[]string{ipc.RoleUI}, except(supervisor.Starting, supervisor.Standby, supervisor.Stopping), time.Second},
	"websites.icons":     {[]string{ipc.RoleUI}, except(supervisor.Starting, supervisor.Standby, supervisor.Stopping), 2 * time.Second},
	"websites.update":    {[]string{ipc.RoleUI}, []string{supervisor.ConsentNeeded, supervisor.Recording, supervisor.Paused, supervisor.SourceRetry, supervisor.SourceError}, 3 * time.Second},
	// The choice of language is kept in the data directory, so only while that
	// is ours and in order. The status tells which one is in force.
	"language.set": {[]string{ipc.RoleUI}, []string{supervisor.ConsentNeeded, supervisor.Recording, supervisor.Paused, supervisor.SourceRetry, supervisor.SourceError, supervisor.ConfigError}, 2 * time.Second},
	// The data jobs answer at once; data.status tells how they go. The paths
	// they take are chosen in the window process, not by the page.
	"data.status":  {[]string{ipc.RoleUI}, All, time.Second},
	"data.backup":  {[]string{ipc.RoleUI}, dataReadable, 2 * time.Second},
	"data.export":  {[]string{ipc.RoleUI}, dataReadable, 2 * time.Second},
	"data.inspect": {[]string{ipc.RoleUI}, dataReplaceable, 2 * time.Second},
	"data.restore": {[]string{ipc.RoleUI}, dataReplaceable, 2 * time.Second},
	// Removes only the unpacked copy made for restoring.
	"data.discard": {[]string{ipc.RoleUI}, All, 2 * time.Second},
}

var (
	dataReadable = []string{supervisor.Recording, supervisor.Paused, supervisor.SourceRetry, supervisor.SourceError}
	// Restoring also where the data itself may be what is wrong; in which of
	// those cases, supervisor.Restorable says.
	dataReplaceable = append([]string{supervisor.ConsentNeeded, supervisor.RecoveryNeed, supervisor.StorageError}, dataReadable...)
)

// Data runs the backup, restore and export jobs. Each call reports whether the
// job was accepted: only one runs at a time.
type Data interface {
	Status() dataops.Status
	Backup(target string) (dataops.Status, bool)
	Export(target string, r csvexport.Request) (dataops.Status, bool)
	Inspect(path string) (dataops.Status, bool)
	Restore(token string) (dataops.Status, bool)
	Discard(token string) dataops.Status
}

// MaxIconSites is how many sites' icons one request may ask for.
const MaxIconSites = 64

// Websites is the switch for website statistics and what the settings show
// about it.
type Websites interface {
	View() (websites.View, error)
	Update(websites.Change) (websites.View, error)
	SiteIcons(hosts []string) (map[string][]byte, error)
}

// Language takes the user's choice of language and has it in force.
type Language interface {
	Choose(lang.Choice) (lang.State, error)
}

// websitesError says only which kind of thing went wrong.
func websitesError(err error) *ipc.Error {
	switch {
	case errors.Is(err, websites.ErrClosed):
		return ipc.E(ipc.CodeBusy, true)
	case errors.Is(err, websites.ErrSite):
		return ipc.E(ipc.CodeInvalid, false)
	case errors.Is(err, websites.ErrFull):
		return ipc.E(ipc.CodeTooLarge, false)
	case errors.Is(err, websites.ErrReadOnly):
		return ipc.E(ipc.CodeIncompatible, false)
	}
	return ipc.E(ipc.CodeStorage, true)
}

// Caps are announced in welcome.
var Caps = []string{"day.read", "days.read", "zone", "status", "capture.rev", "consent", "settings.v2", "events.v1", "data.rev", "data.jobs", "names", "websites", "corrections", "suggestions", "language"}

// UIControl is the part of the composition root that owns the ui process.
type UIControl interface {
	Show() string                      // "started" | "focused" | "native" | "stopping"
	Attached(pid uint32)               // events reach that process from now on
	Leaving(pid uint32, ask uint64)    // it is ending; ask: the last it saw
	Ready(pid uint32)                  // ui.ready from that process
	WebView2(pid uint32, state string) // ui.status
	Connected(pid uint32) bool         // false: refuse with bye ui_exists
	Disconnected(pid uint32)
}

// API is the ipc.Handler for both pipes.
type API struct {
	Sup  *supervisor.Supervisor
	Zone *zone.Provider
	Now  func() time.Time
	UI   UIControl
	Data Data
	// Websites is nil where this system has no link to the extension.
	Websites Websites
	Language Language
	// Burst is told of whatever leaves memory behind: a long read, icons, and
	// a window that has gone. It must not block.
	Burst func()

	mu    sync.Mutex
	uiMu  sync.Mutex // order late UI callbacks against detach
	conns map[*ipc.ServerConn]lease
}

type lease struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func New(sup *supervisor.Supervisor, z *zone.Provider, ui UIControl) *API {
	return &API{Sup: sup, Zone: z, Now: time.Now, UI: ui, conns: map[*ipc.ServerConn]lease{}}
}

// Call implements ipc.Handler.
func (a *API) Call(ctx context.Context, c *ipc.ServerConn, m string, p json.RawMessage) (any, *ipc.Error) {
	r, ok := Table[m]
	if !ok {
		return nil, ipc.E(ipc.CodeBadRequest, false)
	}
	if !slices.Contains(r.roles, c.Role()) {
		return nil, ipc.E(ipc.CodeForbidden, false)
	}
	now := a.Sup.Status()
	ph := now.Phase
	if !slices.Contains(r.phases, ph) || (m == "data.inspect" || m == "data.restore") && !supervisor.Restorable(ph, now.Code) {
		return nil, ipc.Unavailable(ph)
	}
	connection := c.Context()
	if c.Role() == ipc.RoleUI {
		a.mu.Lock()
		connection = a.conns[c].ctx
		a.mu.Unlock()
	}
	if connection == nil || connection.Err() != nil || ctx.Err() != nil {
		return nil, ipc.E(ipc.CodeTimeout, false)
	}
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	type out struct {
		v any
		e *ipc.Error
	}
	ch := make(chan out, 1)
	go func() {
		v, e := a.dispatch(ctx, connection, c, m, p)
		if m == "days.read" || m == "apps.describe" || m == "names.read" || m == "suggestions.read" || m == "corrections.update" {
			a.burst()
		}
		ch <- out{v, e}
	}()
	select {
	case o := <-ch:
		return o.v, o.e
	case <-ctx.Done():
		return nil, ipc.E(ipc.CodeTimeout, true)
	}
}

func decode(p json.RawMessage, v any) *ipc.Error {
	if len(p) == 0 {
		p = json.RawMessage("{}")
	}
	if err := strictjson.Decode(p, v); err != nil {
		return ipc.E(ipc.CodeBadRequest, false)
	}
	return nil
}

func (a *API) dispatch(ctx, connection context.Context, c *ipc.ServerConn, m string, p json.RawMessage) (any, *ipc.Error) {
	switch m {
	case "ui.ready", "ui.status", "ui.leaving":
		a.uiMu.Lock()
		defer a.uiMu.Unlock()
	}
	if connection.Err() != nil || ctx.Err() != nil {
		return nil, ipc.E(ipc.CodeTimeout, false)
	}
	ctl := a.Sup.Control(ctx, connection)
	switch m {
	case "ui.ready", "ui.show", "status.get", "zone.get", "settings.get":
		if err := decode(p, &struct{}{}); err != nil {
			return nil, err
		}
	}
	switch m {
	case "status.get":
		return a.Sup.Status(), nil
	case "zone.get":
		return a.Zone.TableAt(a.Now()), nil
	case "ui.show":
		if a.UI == nil {
			return map[string]string{"action": "native"}, nil
		}
		if a.Sup.Status().Phase == supervisor.Stopping {
			return map[string]string{"action": "stopping"}, nil
		}
		return map[string]string{"action": a.UI.Show()}, nil
	case "ui.ready":
		if a.UI != nil {
			a.UI.Ready(c.PID)
		}
		return struct{}{}, nil
	case "ui.status":
		var q struct {
			WebView2 string `json:"webview2"`
		}
		if e := decode(p, &q); e != nil || !slices.Contains([]string{"ok", "missing", "failed"}, q.WebView2) {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		if a.UI != nil {
			a.UI.WebView2(c.PID, q.WebView2)
		}
		a.Sup.SetAux(func(s *supervisor.Status) { s.UI.WebView2 = q.WebView2 })
		return struct{}{}, nil
	case "ui.leaving":
		var q struct {
			Ask *uint64 `json:"ask"`
		}
		if e := decode(p, &q); e != nil || q.Ask == nil {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		if a.UI != nil {
			a.UI.Leaving(c.PID, *q.Ask)
		}
		return struct{}{}, nil
	case "consent.grant":
		var q struct {
			StatusRev   *uint64 `json:"statusRev"`
			TextVersion *int    `json:"textVersion"`
		}
		if e := decode(p, &q); e != nil || q.StatusRev == nil || q.TextVersion == nil {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		rev, e := ctl.ConsentGrant(*q.StatusRev, *q.TextVersion)
		if e != nil {
			return nil, e
		}
		return map[string]uint64{"statusRev": rev}, nil
	case "settings.get":
		v, e := a.Sup.SettingsGet()
		if e != nil {
			return nil, e
		}
		return v, nil
	case "apps.describe":
		var q struct {
			Rev       uint64   `json:"rev"`
			Keys      []string `json:"keys"`
			CacheOnly bool     `json:"cacheOnly,omitempty"`
		}
		if e := decode(p, &q); e != nil || q.Rev == 0 {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		return a.Sup.Artwork(ctx, q.Rev, q.Keys, q.CacheOnly)
	case "settings.update":
		var q struct {
			Rev   *uint64          `json:"rev"`
			Patch supervisor.Patch `json:"patch"`
		}
		if e := decode(p, &q); e != nil || q.Rev == nil || !q.Patch.ValidShape() {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		v, e := ctl.SettingsUpdate(*q.Rev, q.Patch)
		if e != nil {
			return nil, e
		}
		return v, nil
	case "day.read":
		var q struct {
			Date    string  `json:"date"`
			ZoneRev *uint64 `json:"zoneRev"`
		}
		if e := decode(p, &q); e != nil || q.ZoneRev == nil {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		v, e := a.Sup.ReadDay(ctx, q.Date, *q.ZoneRev)
		if e != nil {
			return nil, e
		}
		return v, nil
	case "days.read":
		var q struct {
			From    string  `json:"from"`
			To      string  `json:"to"`
			ZoneRev *uint64 `json:"zoneRev"`
		}
		if e := decode(p, &q); e != nil || q.ZoneRev == nil {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		v, e := a.Sup.ReadDays(ctx, q.From, q.To, *q.ZoneRev)
		if e != nil {
			return nil, e
		}
		return v, nil
	case "websites.get", "websites.update":
		if a.Websites == nil {
			return nil, ipc.E(ipc.CodeIncompatible, false)
		}
		var v websites.View
		var err error
		if m == "websites.get" {
			var q struct{}
			if e := decode(p, &q); e != nil {
				return nil, e
			}
			v, err = a.Websites.View()
		} else {
			var q websites.Change
			if e := decode(p, &q); e != nil || len(q.Omit) > 2048 || len(q.Keep) > 253 {
				return nil, ipc.E(ipc.CodeBadRequest, false)
			}
			v, err = a.Websites.Update(q)
		}
		if err != nil {
			return nil, websitesError(err)
		}
		return v, nil
	case "websites.icons":
		if a.Websites == nil {
			return nil, ipc.E(ipc.CodeIncompatible, false)
		}
		var q struct {
			Sites []string `json:"sites"`
		}
		if e := decode(p, &q); e != nil || len(q.Sites) == 0 || len(q.Sites) > MaxIconSites ||
			slices.ContainsFunc(q.Sites, func(s string) bool { return len(s) > 253 }) {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		icons, err := a.Websites.SiteIcons(q.Sites)
		if err != nil {
			return nil, websitesError(err)
		}
		return map[string]any{"icons": icons}, nil
	case "names.read":
		var q struct {
			Count *bool `json:"count"`
		}
		if e := decode(p, &q); e != nil || q.Count == nil {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		v, e := a.Sup.NamesRead(ctx, *q.Count)
		if e != nil {
			return nil, e
		}
		return v, nil
	case "suggestions.read":
		var q struct{}
		if e := decode(p, &q); e != nil {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		v, e := a.Sup.SuggestionsRead(ctx)
		if e != nil {
			return nil, e
		}
		return v, nil
	case "names.update":
		var q struct {
			Rev      *uint64               `json:"rev"`
			NamesRev *uint64               `json:"namesRev"`
			Patch    supervisor.NamesPatch `json:"patch"`
		}
		if e := decode(p, &q); e != nil || q.Rev == nil || q.NamesRev == nil || !q.Patch.ValidShape() {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		v, e := ctl.NamesUpdate(*q.Rev, *q.NamesRev, q.Patch)
		if e != nil {
			return nil, e
		}
		return v, nil
	case "corrections.read":
		var q struct{}
		if e := decode(p, &q); e != nil {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		v, e := a.Sup.CorrectionsRead()
		if e != nil {
			return nil, e
		}
		return v, nil
	case "corrections.update":
		var q struct {
			Rev      *uint64                   `json:"rev"`
			Add      *supervisor.AddCorrection `json:"add,omitempty"`
			Undo     *int64                    `json:"undo,omitempty"`
			UndoMore []int64                   `json:"undoMore,omitempty"`
		}
		if e := decode(p, &q); e != nil || q.Rev == nil {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		v, e := ctl.CorrectionsUpdate(*q.Rev, supervisor.CorrectionsPatch{Add: q.Add, Undo: q.Undo, UndoMore: q.UndoMore})
		if e != nil {
			return nil, e
		}
		return v, nil
	case "capture.setPaused":
		var q struct {
			Paused  *bool   `json:"paused"`
			BaseRev *uint64 `json:"baseRev"`
			// For is how long a pause lasts; absent, until it is ended.
			For *pause.Choice `json:"for,omitempty"`
		}
		if e := decode(p, &q); e != nil || q.Paused == nil || q.BaseRev == nil ||
			q.For != nil && (!*q.Paused || *q.For == pause.Open || !q.For.Valid()) {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		var v supervisor.PauseResult
		var e *ipc.Error
		if q.For != nil {
			v, e = ctl.PauseFor(*q.For, *q.BaseRev)
		} else {
			v, e = ctl.SetPaused(*q.Paused, *q.BaseRev)
		}
		if e != nil {
			return nil, e
		}
		return v, nil
	case "notice.dismiss":
		var q struct {
			Kind        string `json:"kind"`
			Lost        *int   `json:"lost,omitempty"`
			Unconfirmed *int   `json:"unconfirmed,omitempty"`
		}
		if e := decode(p, &q); e != nil {
			return nil, e
		}
		switch q.Kind {
		case "last", "reset", "settled", "names", "corrections":
			if q.Lost != nil || q.Unconfirmed != nil {
				return nil, ipc.E(ipc.CodeBadRequest, false)
			}
			rev, e := ctl.DismissNotice(q.Kind, 0, 0)
			if e != nil {
				return nil, e
			}
			return map[string]uint64{"statusRev": rev}, nil
		case "write":
			if q.Lost == nil || q.Unconfirmed == nil || *q.Lost < 0 || *q.Unconfirmed < 0 || (*q.Lost == 0 && *q.Unconfirmed == 0) {
				return nil, ipc.E(ipc.CodeBadRequest, false)
			}
			rev, e := ctl.DismissNotice(q.Kind, *q.Lost, *q.Unconfirmed)
			if e != nil {
				return nil, e
			}
			return map[string]uint64{"statusRev": rev}, nil
		default:
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
	case "data.status", "data.backup", "data.export", "data.inspect", "data.restore", "data.discard":
		return a.data(m, p)
	case "language.set":
		var q struct {
			Choice lang.Choice `json:"choice"`
		}
		if e := decode(p, &q); e != nil || !q.Choice.Valid() {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		if a.Language == nil {
			return nil, ipc.E(ipc.CodeIncompatible, false)
		}
		v, err := a.Language.Choose(q.Choice)
		if err != nil {
			return nil, ipc.E(ipc.CodeStorage, true)
		}
		return v, nil
	case "phase.retry":
		var q struct {
			StatusRev *uint64 `json:"statusRev"`
		}
		if e := decode(p, &q); e != nil || q.StatusRev == nil {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		rev, e := ctl.Retry(*q.StatusRev)
		if e != nil {
			return nil, e
		}
		return map[string]uint64{"statusRev": rev}, nil
	}
	return nil, ipc.E(ipc.CodeBadRequest, false)
}

func (a *API) data(m string, p json.RawMessage) (any, *ipc.Error) {
	var q struct {
		Path  string `json:"path,omitempty"`
		Token string `json:"token,omitempty"`
		From  string `json:"from,omitempty"`
		To    string `json:"to,omitempty"`
		Kind  string `json:"kind,omitempty"`
	}
	if e := decode(p, &q); e != nil {
		return nil, e
	}
	if a.Data == nil {
		return nil, ipc.E(ipc.CodeBadRequest, false)
	}
	var st dataops.Status
	accepted := true
	switch m {
	case "data.status":
		return a.Data.Status(), nil
	case "data.backup":
		st, accepted = a.Data.Backup(q.Path)
	case "data.export":
		st, accepted = a.Data.Export(q.Path, csvexport.Request{Kind: csvexport.Kind(q.Kind), From: q.From, To: q.To})
	case "data.inspect":
		st, accepted = a.Data.Inspect(q.Path)
	case "data.restore":
		st, accepted = a.Data.Restore(q.Token)
	case "data.discard":
		return a.Data.Discard(q.Token), nil
	}
	if !accepted {
		return nil, ipc.E(ipc.CodeBusy, true)
	}
	return st, nil
}

// ---------- events ----------

// Admit is the ui pipe's Admit hook.
func (a *API) Admit(c *ipc.ServerConn) string {
	if a.UI != nil && !a.UI.Connected(c.PID) {
		return "ui_exists"
	}
	return ""
}

func (a *API) Attach(c *ipc.ServerConn) {
	a.mu.Lock()
	if old, ok := a.conns[c]; ok {
		old.cancel()
	}
	ctx, cancel := context.WithCancel(c.Context())
	a.conns[c] = lease{ctx, cancel}
	a.mu.Unlock()
	if a.Sup != nil && a.Sup.Status().Phase == supervisor.Stopping {
		c.PushExiting()
	}
	if a.UI != nil {
		a.UI.Attached(c.PID)
	}
}

func (a *API) Detach(c *ipc.ServerConn) {
	a.mu.Lock()
	if old, ok := a.conns[c]; ok {
		old.cancel()
	}
	delete(a.conns, c)
	left := len(a.conns)
	a.mu.Unlock()
	if left == 0 && a.Sup != nil {
		a.Sup.ForgetNames()
	}
	a.burst()
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if a.UI != nil {
		a.UI.Disconnected(c.PID)
	}
}

func (a *API) each(f func(c *ipc.ServerConn)) {
	a.mu.Lock()
	cs := make([]*ipc.ServerConn, 0, len(a.conns))
	for c := range a.conns {
		cs = append(cs, c)
	}
	a.mu.Unlock()
	for _, c := range cs {
		f(c)
	}
}

func (a *API) burst() {
	if a.Burst != nil {
		a.Burst()
	}
}

// Windows counts the connected ui clients.
func (a *API) Windows() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.conns)
}

// OnStatus forwards a status; entering stopping also sends app.exiting.
func (a *API) OnStatus(st supervisor.Status) {
	a.each(func(c *ipc.ServerConn) {
		c.PushStatus(st)
		if st.Phase == supervisor.Stopping {
			c.PushExiting()
		}
	})
}

// OnChange maps a committed change to local dates (offset-segment walk)
// and merges it into every connection.
func (a *API) OnChange(ch collector.Change, storeGen uint64) {
	loc, rev := a.Zone.Current()
	dates := zone.Dates(ch.Start, ch.End, loc)
	if len(dates) == 0 {
		return
	}
	a.each(func(c *ipc.ServerConn) { c.PushDay(ch.DataVersion, storeGen, rev, dates) })
}

// OnZone pushes the new table after a zone revision change.
func (a *API) OnZone() {
	t := a.Zone.TableAt(a.Now())
	a.each(func(c *ipc.ServerConn) { c.PushZone(t) })
}

// Focus asks the connected window to come forward.
func (a *API) Focus(ask uint64) { a.each(func(c *ipc.ServerConn) { c.PushFocus(ask) }) }

// Panel passes a click at the tray icon to the connected window process.
func (a *API) Panel(v json.RawMessage) { a.each(func(c *ipc.ServerConn) { c.PushPanel(v) }) }

// Exiting tells connected windows to close.
func (a *API) Exiting() { a.each(func(c *ipc.ServerConn) { c.PushExiting() }) }

// WaitForUIExit gives the last window a bounded chance to consume the
// exit event. The link closes its end after delivery. EOF or timeout says
// nothing about process cleanup, which remains the window's responsibility.
func (a *API) WaitForUIExit(budget time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	a.each(func(c *ipc.ServerConn) {
		c.PushExiting()
		select {
		case <-c.Context().Done():
		case <-ctx.Done():
		}
	})
}
