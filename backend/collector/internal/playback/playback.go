// Package playback answers one question: is the foreground application showing
// something that is watched without touching the computer, a video or a
// meeting? It knows nothing about windows, counting or storage.
//
// The only evidence is the Windows request to keep the display on. The listed
// applications hold it while they play or meet; for players that includes what
// they treat as video, muted or not, such as music shown with a picture. A pure
// audio page does not. No title, address, device or other content is read.
package playback

import "strings"

// The recognised applications: one line each, naming the executables that own
// its windows, in lower case. A line moves to confirmed once the application
// has been seen counting on real Windows. One that cannot be confirmed does not
// ship: delete its line.
var (
	confirmed = [][]string{}
	awaiting  = [][]string{
		{"chrome.exe"},
		{"msedge.exe"},
		{"firefox.exe"},
		{"vlc.exe"},
		{"mpv.exe"},
		{"potplayermini64.exe", "potplayermini.exe", "potplayer64.exe", "potplayer.exe"},
		{"哔哩哔哩.exe"},      // Bilibili
		{"qqlive.exe"},    // Tencent Video
		{"wemeetapp.exe"}, // Tencent Meeting
		{"zoom.exe"},
	}
)

var listed = index(confirmed, awaiting)

func index(lists ...[][]string) map[string]bool {
	names := map[string]bool{}
	for _, list := range lists {
		for _, application := range list {
			for _, executable := range application {
				names[executable] = true
			}
		}
	}
	return names
}

// displayRequired is ES_DISPLAY_REQUIRED.
const displayRequired = 0x2

// Detector reads the execution state afresh for every answer, so that counting
// stops as soon as the application lets go of the display.
type Detector struct {
	state func() (flags uint32, ok bool)
}

// New uses the given reader of the system execution state.
func New(state func() (flags uint32, ok bool)) Detector { return Detector{state: state} }

// Playing reports whether the focused executable is listed while the display
// is requested. The request is system wide and names no holder: a listed
// application that has focus and plays nothing is still reported when something
// else holds it. An unknown state is never reported.
func (d Detector) Playing(executable string) bool {
	if d.state == nil || !listed[strings.ToLower(executable)] {
		return false
	}
	flags, ok := d.state()
	return ok && flags&displayRequired != 0
}
