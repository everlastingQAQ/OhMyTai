package collector

import (
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/internal/probe"
)

// assemble completes the probe. Programs resolved by identity have no media
// source IDs, so their video is answered by the player signal. It is kept out
// of the Windows files so that this wiring is tested on every platform.
func assemble(p probe.Pipeline, lookup native.Lookup, player probe.Player) probe.Pipeline {
	if lookup != nil {
		p.Player = player
	}
	return p
}
