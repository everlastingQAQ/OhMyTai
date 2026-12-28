package bg

import (
	"testing"
	"unicode/utf16"

	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/supervisor"
)

// A balloon takes 255 units: the longest the background can come to say in
// one still fits, in either language.
func TestNoticesFitABalloon(t *testing.T) {
	for _, l := range []lang.Lang{lang.ZH, lang.EN} {
		var longest string
		keep := func(s string) {
			if len(utf16.Encode([]rune(s))) > len(utf16.Encode([]rune(longest))) {
				longest = s
			}
		}
		for _, exit := range []string{"ok", "unfinished", "source_failed", "close_failed", "write_failed"} {
			for _, phase := range []string{supervisor.Recording, supervisor.Paused, supervisor.ConsentNeeded, supervisor.StorageError} {
				for _, held := range []bool{false, true} {
					for _, recovered := range []bool{false, true} {
						st := supervisor.Status{Language: l, Phase: phase, LastExit: &exit, LastLost: 86400, LastUnconfirmed: 86400, Unclean: true, Held: held, Recovered: recovered}
						// Settings that were reset leave nothing to be paused.
						if phase == supervisor.ConsentNeeded {
							st.Settings = "reset"
						}
						var a announcer
						keep(a.next(st))
					}
				}
			}
		}
		for _, t := range []lang.Text{recoveredNotice, notRecording, overdueNotice, stillPaused, endlessNotice, recordingMoved, stateMoved, stayedPaused, linkDown} {
			keep(t.In(l))
		}
		if n := len(utf16.Encode([]rune(longest))); n > 255 {
			t.Errorf("%v: %d units: %q", l, n, longest)
		} else {
			t.Logf("%v: longest %d: %q", l, n, longest)
		}
	}
}
