// Package media confirms foreground video without audio or media metadata.
package media

import (
	"time"

	"ohmytai/backend/collector/internal/native"
)

// The nullable Windows.Media.MediaPlaybackType: only nil allows progress
// inference. Unknown enum values and Music/Image are explicit negatives.
type kind uint8

const (
	absent kind = iota
	music
	video
	image
)

type playback struct {
	kind              kind
	position, updated int64 // WinRT 100ns units
}
type matcher struct {
	key   native.Key
	prior playback
}

func (m *matcher) match(job native.Job, playing []playback) bool {
	last := *m
	*m = matcher{}
	if len(playing) != 1 {
		return false
	}
	p := playing[0]
	if p.kind != absent {
		return p.kind == video
	}
	if !job.Fullscreen || p.position < 0 {
		return false
	}
	// Corresponding update, not the position extrapolated by a player.
	age := job.At.UnixMilli() + 11644473600000 - p.updated/10000
	if age < -100 || age > 2500 {
		return false
	}
	m.key, m.prior = job.Key, p
	if last.key != job.Key || last.prior.updated == 0 {
		return false
	}
	dt, dp := p.updated-last.prior.updated, p.position-last.prior.position
	return dt > 0 && dt <= int64(3*time.Second/100) && dp >= dt/4 && dp > 0 && dp <= dt*4
}
