package bg

import (
	"testing"
	"time"

	"ohmytai/desktop/internal/lang"
)

// The figure shown on hovering is today's, or there is none: after midnight
// yesterday's is taken back before the new one is read.
func TestTodaysFigureIsNeverYesterdays(t *testing.T) {
	today, seconds := "2026-12-24", int64(3600)
	var shown []string
	var day *todayText
	day = &todayText{
		today:   func() string { return today },
		changed: func() { shown = append(shown, day.text(lang.ZH)) },
		read:    func() (string, int64, bool) { return today, seconds, true },
	}
	day.update()
	if got := day.text(lang.ZH); got != "1 小时" {
		t.Fatal(got)
	}
	day.expire()
	if len(shown) != 1 {
		t.Fatal("a current figure was taken back", shown)
	}
	today, seconds = "2026-12-25", 120
	if got := day.text(lang.ZH); got != "" {
		t.Fatal("yesterday's:", got)
	}
	day.expire()
	day.expire()
	day.update()
	if len(shown) != 3 || shown[1] != "" || shown[2] != "2 分钟" {
		t.Fatalf("%q", shown)
	}

	// The same where hovering comes first, with a read that fails.
	today = "2026-12-26"
	day.read = func() (string, int64, bool) { return today, 0, false }
	day.update()
	if len(shown) != 4 || shown[3] != "" {
		t.Fatalf("%q", shown)
	}
}

// Time that is corrected shows in the figure without waiting for a hover.
func TestTheFigureFollowsACorrection(t *testing.T) {
	reads := make(chan struct{}, 8)
	day := &todayText{
		today:   func() string { return "2026-12-25" },
		changed: func() {},
		read: func() (string, int64, bool) {
			reads <- struct{}{}
			return "2026-12-25", 60, true
		},
	}
	day.follow("recording", 1)
	<-reads
	for day.busy.Load() {
		time.Sleep(time.Millisecond)
	}
	day.follow("recording", 1) // nothing new
	day.follow("recording", 2)
	select {
	case <-reads:
	case <-time.After(5 * time.Second):
		t.Fatal("not read again")
	}
	if len(reads) != 0 {
		t.Fatal("read without cause")
	}
}
