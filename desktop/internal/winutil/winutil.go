// Package winutil wraps the few Win32 identity and UI calls both modes need:
// user and logon SIDs, session numbers, image paths, elevation and message
// boxes. Non-Windows builds get inert stand-ins so the logic packages test
// on Linux.
package winutil

import "strings"

// Message box flags (subset of MB_*).
const (
	MBOK          = 0x0
	MBOKCancel    = 0x1
	MBYesNo       = 0x4
	MBIconError   = 0x10
	MBIconWarning = 0x30
	MBIconInfo    = 0x40
	MBDefButton2  = 0x100
	MBTopmost     = 0x40000
	IDOK          = 1
	IDYes         = 6
	IDNo          = 7
)

// SamePath compares two image paths the way the pipe identity check does.
func SamePath(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(clean(a), clean(b))
}

func clean(p string) string {
	p = strings.ReplaceAll(p, "/", `\`)
	p = strings.TrimPrefix(p, `\\?\`)
	return p
}
