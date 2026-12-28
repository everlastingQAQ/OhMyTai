package pause

import (
	"encoding/json"
	"time"

	"ohmytai/desktop/internal/strictjson"
)

// A pause without an end is easily forgotten. It is spoken of once the
// computer has been in use for a while, and then at most once a day.
const (
	remindAfter = 3 * time.Hour
	remindEvery = 24 * time.Hour
	// longest counts for one tick: a longer gap was sleep, not use.
	longest = 90 * time.Second
)

// Reminder counts use during a pause without an end. Said is when it last
// spoke, which its owner keeps across runs.
type Reminder struct {
	Said time.Time
	used time.Duration
	last time.Time // the tick before; zero: none in this pause
}

// Tick is called about once a minute. open: paused, with no end. inUse: someone
// is at the computer. True means: speak now.
func (r *Reminder) Tick(now time.Time, open, inUse bool) bool {
	if !open {
		r.used, r.last = 0, time.Time{}
		return false
	}
	step := time.Duration(0)
	if !r.last.IsZero() {
		step = min(max(now.Sub(r.last), 0), longest)
	}
	r.last = now
	if !inUse {
		return false
	}
	r.used += step
	// A clock set back counts as no time passed; one far in the past of what
	// was kept, as a kept time that means nothing.
	if since := now.Sub(r.Said); r.used < remindAfter || since < remindEvery && since > -remindEvery {
		return false
	}
	r.Said = now
	return true
}

type said struct {
	Version int   `json:"version"`
	At      int64 `json:"at"`
}

// EncodeSaid is Said as it is kept.
func (r Reminder) EncodeSaid() []byte {
	b, _ := json.Marshal(said{version, r.Said.Unix()})
	return append(b, '\n')
}

// DecodeSaid takes over what was kept; anything else leaves r as it was.
func (r *Reminder) DecodeSaid(b []byte) {
	var s said
	if strictjson.Decode(b, &s) == nil && s.Version == version && s.At > 0 {
		r.Said = time.Unix(s.At, 0)
	}
}
