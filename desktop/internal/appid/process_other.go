//go:build !windows || !amd64

package appid

import (
	"context"

	"ohmytai/desktop/internal/lang"
)

// Only synthetic EXE fixtures are available on this platform. The native
// collector itself remains unavailable.
func InspectProcess(p Process) (Identity, Locator) {
	if SharedHost(p.Exe) {
		return Identity{}, Locator{}
	}
	return Classic(p.Exe, "", ""), p.Locator
}

func Interactive() bool                                   { return true } // synthetic tests only
func ReadArtwork(Identity, Locator) Artwork               { return Artwork{} }
func newSessionArtworkReader() (Reader, func())           { return ReadArtwork, func() {} }
func PickFile(string, lang.Lang) *Choice                  { return nil }
func Choices(context.Context, string, lang.Lang) []Choice { return []Choice{} }
