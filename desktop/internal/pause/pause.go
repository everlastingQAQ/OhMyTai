// Package pause is the timing of a pause: what was asked for, the moment it
// ends, the record of that for a later run, and when to speak of a pause that
// has no end. It reads no clock and no file, and knows nothing of recording,
// of the settings or of any window.
//
// In doubt a pause has no end: a record that cannot be read, is of a later
// layout or contradicts itself or the clock is as good as none.
package pause

import (
	"encoding/json"
	"errors"
	"time"

	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/strictjson"
	"ohmytai/desktop/internal/zone"
)

// Choice is how long a pause is asked for.
type Choice string

const (
	Open     Choice = ""         // until someone goes on
	HalfHour Choice = "30m"      //
	Hour     Choice = "1h"       //
	Tomorrow Choice = "tomorrow" // until the next day begins
)

func (c Choice) Valid() bool {
	return c == Open || c == HalfHour || c == Hour || c == Tomorrow
}

// End is the end of one pause.
type End struct {
	// Rev and Consent name the saved pause this belongs to: the revision of
	// the settings that hold it and when recording was agreed to. Another
	// revision is another state of things.
	Rev     uint64
	Consent string
	From    time.Time // when it was asked for
	// One of the two: a moment, or the date at whose start it ends. The start
	// is taken in the zone of the time it is asked about.
	Until time.Time
	Day   string
}

// New is the end of a pause asked for now; false when it has none.
func New(c Choice, now time.Time, loc *time.Location) (End, bool) {
	now = now.Truncate(time.Second)
	switch c {
	case HalfHour:
		return End{From: now, Until: now.Add(30 * time.Minute)}, true
	case Hour:
		return End{From: now, Until: now.Add(time.Hour)}, true
	case Tomorrow:
		return End{From: now, Day: addDays(date(now, loc), 1)}, true
	}
	return End{}, false
}

// Verdict is what an end means at a moment.
type Verdict int

const (
	Waiting Verdict = iota // it is still to come
	Passed                 // recording is to go on
	Doubt                  // it cannot be trusted: the pause has no end
)

const (
	// slack is how far a clock may be set back without contradicting a pause.
	slack = 5 * time.Minute
	// farthest is the longest a pause until tomorrow can last, whatever the
	// zone does meanwhile.
	farthest = 50 * time.Hour
)

// Check says where e stands at now, and the moment it ends.
func (e End) Check(now time.Time, loc *time.Location) (time.Time, Verdict) {
	at := e.Until
	if e.Day != "" {
		var ok bool
		if at, ok = dayStart(e.Day, loc); !ok {
			return time.Time{}, Doubt
		}
	}
	switch {
	case now.Before(e.From.Add(-slack)), at.Sub(e.From) > farthest, e.From.Sub(at) > farthest:
		return time.Time{}, Doubt
	case now.Before(at):
		return at, Waiting
	}
	return at, Passed
}

// Label says in l when recording goes on: "18:03", "明天", or else the date.
func (e End) Label(now time.Time, loc *time.Location, l lang.Lang) string {
	at, v := e.Check(now, loc)
	switch {
	case v == Doubt:
		return ""
	case e.Day == "":
		return at.In(loc).Format("15:04")
	case e.Day == addDays(date(now, loc), 1):
		return tomorrow.In(l)
	}
	d, err := time.Parse(time.DateOnly, e.Day)
	if err != nil {
		return ""
	}
	return d.Format(dateLayout.In(l))
}

var (
	tomorrow = lang.T("明天", "tomorrow")
	// dateLayout is a layout of the time package.
	dateLayout = lang.T("1月2日", "Jan 2")
)

func date(t time.Time, loc *time.Location) string { return t.In(loc).Format(time.DateOnly) }

func addDays(day string, n int) string {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	return d.AddDate(0, 0, n).Format(time.DateOnly)
}

// dayStart is the first moment of that date, or of the first one after it
// where the zone skips it, by the same walk through the zone as the day views.
func dayStart(day string, loc *time.Location) (time.Time, bool) {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return time.Time{}, false
	}
	for _, r := range zone.Runs(d.Add(-36*time.Hour), d.Add(60*time.Hour), loc) {
		if r.Date >= day {
			return time.Unix(r.Start, 0), true
		}
	}
	return time.Time{}, false
}

// ---------- the record ----------

const version = 1

type record struct {
	Version int    `json:"version"`
	Rev     uint64 `json:"rev"`
	Consent string `json:"consent"`
	From    int64  `json:"from"`
	Until   int64  `json:"until,omitempty"`
	Day     string `json:"day,omitempty"`
}

// ErrRecord is a record that cannot be used.
var ErrRecord = errors.New("pause: unusable record")

// Encode is e as it is kept.
func (e End) Encode() []byte {
	r := record{Version: version, Rev: e.Rev, Consent: e.Consent, From: e.From.Unix(), Day: e.Day}
	if e.Day == "" {
		r.Until = e.Until.Unix()
	}
	b, _ := json.Marshal(r)
	return append(b, '\n')
}

// Decode reads a record of this layout and no other.
func Decode(b []byte) (End, error) {
	var r record
	if len(b) > 1024 || strictjson.Decode(b, &r) != nil || r.Version != version || r.From <= 0 ||
		(r.Until > 0) == (r.Day != "") || r.Until < 0 || r.Day == "" && r.Until < r.From {
		return End{}, ErrRecord
	}
	if _, err := time.Parse(time.DateOnly, r.Day); r.Day != "" && err != nil {
		return End{}, ErrRecord
	}
	e := End{Rev: r.Rev, Consent: r.Consent, From: time.Unix(r.From, 0), Day: r.Day}
	if r.Day == "" {
		e.Until = time.Unix(r.Until, 0)
	}
	return e, nil
}
