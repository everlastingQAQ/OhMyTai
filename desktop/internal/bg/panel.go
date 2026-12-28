package bg

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"ohmytai/desktop/internal/flyout"
	"ohmytai/desktop/internal/hostapi"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/tray"
	"ohmytai/desktop/internal/uiproc"
	"ohmytai/desktop/internal/zone"
)

// What the tray icon needs of the others: a click on its way to the window
// process, and today's time for the text shown on hovering.

func clickBytes(c tray.Click) []byte {
	rect := func(r tray.Rect) flyout.Rect { return flyout.Rect{L: int(r.L), T: int(r.T), R: int(r.R), B: int(r.B)} }
	b, _ := json.Marshal(flyout.Click{Icon: rect(c.Icon), Bar: rect(c.Bar), Keyboard: c.Keyboard, DownAt: c.DownAt.UnixMilli()})
	return b
}

// send passes a request to the window process as it understands it.
func send(api *hostapi.API, a uiproc.Ask) {
	if a.Panel == nil {
		api.Focus(a.Seq)
		return
	}
	ask := flyout.Ask{Ask: a.Seq}
	if json.Unmarshal(a.Panel, &ask.Click) != nil {
		return
	}
	if b, err := json.Marshal(ask); err == nil {
		api.Panel(b)
	}
}

// todayText is today's time as last read, and the day it is of. It is put into
// words when it is shown, so a change of language takes it along. It is read when
// someone is about to see it, when recording starts or stops and when time is
// corrected, never on a timer of its own. Once that day is over it is not given
// out as today's.
type todayText struct {
	read    func() (date string, seconds int64, ok bool)
	today   func() string // the date now, as read names dates
	changed func()

	busy    atomic.Bool
	mu      sync.Mutex
	known   bool // seconds holds a figure
	seconds int64
	date    string
	phase   string
	corr    uint64 // Status.CorrectionsRev
}

func (t *todayText) text(l lang.Lang) string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.known || t.date != t.today() {
		return ""
	}
	return spent(l, t.seconds)
}

// expire takes back a figure whose day is over, also where it is on show.
func (t *todayText) expire() {
	if t == nil {
		return
	}
	t.mu.Lock()
	over := t.known && t.date != t.today()
	if over {
		t.known = false
	}
	t.mu.Unlock()
	if over {
		t.changed()
	}
}

func (t *todayText) follow(phase string, corrections uint64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	changed := t.phase != phase || t.corr != corrections
	t.phase, t.corr = phase, corrections
	t.mu.Unlock()
	if changed {
		go t.update()
	}
}

func (t *todayText) update() {
	t.expire() // before the read, which may take a while
	if !t.busy.CompareAndSwap(false, true) {
		return
	}
	defer t.busy.Store(false)
	date, seconds, ok := t.read()
	t.mu.Lock()
	// Whether what is shown changes, which is the same in either language.
	changed := t.known != ok || ok && spent(lang.ZH, t.seconds) != spent(lang.ZH, seconds)
	t.known, t.seconds, t.date = ok, seconds, date
	t.mu.Unlock()
	if changed {
		t.changed()
	}
}

func dateNow(z *zone.Provider) func() string {
	return func() string {
		loc, _ := z.Current()
		return time.Now().In(loc).Format(time.DateOnly)
	}
}

func daySeconds(sup *supervisor.Supervisor, z *zone.Provider) func() (string, int64, bool) {
	today := dateNow(z)
	return func() (string, int64, bool) {
		date := today()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		day, _, err := sup.Day(ctx, date)
		if err != nil {
			return date, 0, false
		}
		return date, int64(day.Snapshot.Unified.TotalSeconds), true
	}
}

// spent writes a duration as the window does.
func spent(l lang.Lang, seconds int64) string {
	if seconds > 0 && seconds < 60 {
		return spentSeconds.Format(l, seconds)
	}
	n := (seconds + 30) / 60
	switch {
	case n < 60:
		return spentMinutes.Format(l, n)
	case n%60 == 0:
		return spentHours.Format(l, n/60)
	}
	return spentBoth.Format(l, n/60, n%60)
}
