// Package hostapi implements the pipe methods on top of the supervisor and
// fans out events to connected ui clients. The phase permission table is
// 02-ipc §5.1 with the M1 settings.get erratum below.
package hostapi

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/strictjson"
	"ohmytai/desktop/internal/supervisor"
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
	"status.get":        {[]string{ipc.RoleUI, ipc.RoleActivate}, All, time.Second},
	"zone.get":          {[]string{ipc.RoleUI}, All, time.Second},
	"ui.show":           {[]string{ipc.RoleActivate}, All, 2 * time.Second},
	"ui.ready":          {[]string{ipc.RoleUI}, All, time.Second},
	"ui.status":         {[]string{ipc.RoleUI}, All, time.Second},
	"consent.grant":     {[]string{ipc.RoleUI}, []string{supervisor.ConsentNeeded}, 2 * time.Second},
	"settings.get":      {[]string{ipc.RoleUI}, except(supervisor.Starting, supervisor.Standby), time.Second},
	"apps.describe":     {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused}, 2 * time.Second},
	"settings.update":   {[]string{ipc.RoleUI}, []string{supervisor.ConsentNeeded, supervisor.Recording, supervisor.Paused, supervisor.ConfigError}, 3 * time.Second},
	"day.read":          {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused, supervisor.SourceRetry, supervisor.SourceError}, 2 * time.Second},
	"days.read":         {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused, supervisor.SourceRetry, supervisor.SourceError}, 2 * time.Second},
	"capture.setPaused": {[]string{ipc.RoleUI}, []string{supervisor.Recording, supervisor.Paused}, 2 * time.Second},
	"notice.dismiss":    {[]string{ipc.RoleUI}, except(supervisor.Starting, supervisor.Standby, supervisor.Stopping), time.Second},
	"phase.retry":       {[]string{ipc.RoleUI}, []string{supervisor.SourceError, supervisor.StorageError, supervisor.RecoveryNeed, supervisor.ConfigError}, time.Second},
}

// Caps are announced in welcome.
var Caps = []string{"day.read", "days.read", "zone", "status", "capture.rev", "consent", "settings.v2", "events.v1", "data.rev"}

// UIControl is the part of the composition root that owns the ui process.
type UIControl interface {
	Show() string                      // "started" | "focused" | "native" | "stopping"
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
	ph := a.Sup.Status().Phase
	if !slices.Contains(r.phases, ph) {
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
		if m == "days.read" || m == "apps.describe" {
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
	case "ui.ready", "ui.status":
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
	case "capture.setPaused":
		var q struct {
			Paused  *bool   `json:"paused"`
			BaseRev *uint64 `json:"baseRev"`
		}
		if e := decode(p, &q); e != nil || q.Paused == nil || q.BaseRev == nil {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		v, e := ctl.SetPaused(*q.Paused, *q.BaseRev)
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
		case "last", "reset", "settled":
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
}

func (a *API) Detach(c *ipc.ServerConn) {
	a.mu.Lock()
	if old, ok := a.conns[c]; ok {
		old.cancel()
	}
	delete(a.conns, c)
	a.mu.Unlock()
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
func (a *API) Focus() { a.each(func(c *ipc.ServerConn) { c.PushFocus() }) }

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
