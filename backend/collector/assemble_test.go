package collector

import (
	"testing"

	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/internal/playback"
	"ohmytai/backend/collector/internal/probe"
)

// Video in the desktop build hangs on two hand-overs that only Windows code
// calls: the executable name has to reach the program, and the player signal
// has to reach the probe.
func TestResolvedProgramsReachThePlayerSignal(t *testing.T) {
	var seen string
	lookup := native.Lookup(func(f native.Foreground) string { seen = f.Executable; return "Player" })
	signal := playback.New(func() (uint32, bool) { return 0x2, true })

	program := lookup.Program(native.Key{}, 0, "mpv.exe", nil)
	if program == nil || program.App != "Player" || len(program.MediaIDs) != 0 || seen != "mpv.exe" {
		t.Fatal(program, seen)
	}
	p := assemble(probe.Pipeline{}, lookup, signal)
	if p.Player == nil || !p.Player.Playing(program.Executable) {
		t.Fatal("the player signal does not reach a resolved program")
	}

	// Configured programs name their media sources and keep to those.
	if assemble(probe.Pipeline{}, nil, signal).Player != nil {
		t.Fatal("configured programs use the player signal")
	}
	unknown := native.Lookup(func(native.Foreground) string { return "" })
	if unknown.Program(native.Key{}, 0, "mpv.exe", nil) != nil {
		t.Fatal("an ineligible foreground has a program")
	}
}
