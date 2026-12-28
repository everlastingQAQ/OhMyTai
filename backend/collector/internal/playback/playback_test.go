package playback

import (
	"slices"
	"strings"
	"testing"
)

func held(flags uint32, ok bool) func() (uint32, bool) {
	return func() (uint32, bool) { return flags, ok }
}

func TestPlayingNeedsAPlayerAndTheDisplayRequest(t *testing.T) {
	const system, display = 0x1, 0x2
	for _, v := range []struct {
		executable string
		flags      uint32
		ok, want   bool
	}{
		{"chrome.exe", system | display, true, true},
		{"msedge.exe", display, true, true},
		{"firefox.exe", display, true, true},
		{"vlc.exe", system | display, true, true},
		{"mpv.exe", display, true, true},
		{"Chrome.EXE", display, true, true},
		// Paused, ended, or audio alone: nothing asks for the display.
		{"chrome.exe", system, true, false},
		{"vlc.exe", 0, true, false},
		// A failed read says nothing, whatever it left behind.
		{"chrome.exe", display, false, false},
		// Not listed: another application's video is not its video.
		{"code.exe", display, true, false},
		{"spotify.exe", display, true, false},
		// Helpers installed beside the listed applications are not them; the
		// first of these asks for the display itself while mirroring a phone.
		{"airhost.exe", display, true, false},
		{"cpthost.exe", display, true, false},
		{"wemeetcrashhandler.exe", display, true, false},
		{"qqliveservice.exe", display, true, false},
		{"killpot64.exe", display, true, false},
		{"", display, true, false},
	} {
		if got := New(held(v.flags, v.ok)).Playing(v.executable); got != v.want {
			t.Errorf("%q flags=%#x ok=%v: %v", v.executable, v.flags, v.ok, got)
		}
	}
}

// Walks the list itself, so that dropping an application stays one line.
func TestEveryListedApplicationInAnyCaseUntilItLetsGo(t *testing.T) {
	seen := map[string]bool{}
	for _, application := range slices.Concat(confirmed, awaiting) {
		if len(application) == 0 {
			t.Fatal("an application without an executable")
		}
		for _, executable := range application {
			if executable != strings.ToLower(executable) || !strings.HasSuffix(executable, ".exe") || seen[executable] {
				t.Fatal("malformed or listed twice", executable)
			}
			seen[executable] = true
			for _, name := range []string{executable, strings.ToUpper(executable)} {
				flags, ok := uint32(0x3), true
				d := New(func() (uint32, bool) { return flags, ok })
				if !d.Playing(name) {
					t.Error("not recognised", name)
				}
				flags = 0x1 // paused, or the meeting left
				if d.Playing(name) {
					t.Error("still reported after the display was released", name)
				}
				flags, ok = 0x3, false
				if d.Playing(name) {
					t.Error("reported on an unknown state", name)
				}
			}
		}
	}
}

func TestStateIsReadOnlyForPlayersAndEveryTime(t *testing.T) {
	reads, flags := 0, uint32(0x2)
	d := New(func() (uint32, bool) { reads++; return flags, true })
	if d.Playing("editor.exe") || reads != 0 {
		t.Fatal("read for an application that cannot matter", reads)
	}
	if !d.Playing("mpv.exe") {
		t.Fatal("not playing")
	}
	flags = 0 // playback ended: the next answer must not remember the last one
	if d.Playing("mpv.exe") || reads != 2 {
		t.Fatal("latched", reads)
	}
}

func TestNoStateSource(t *testing.T) {
	if (Detector{}).Playing("chrome.exe") || New(nil).Playing("chrome.exe") {
		t.Fatal("playing without a signal")
	}
}
