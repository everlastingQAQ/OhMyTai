package media

import (
	"testing"
	"time"

	"ohmytai/backend/collector/internal/native"
)

func TestUniquePlayingAndProgress(t *testing.T) {
	j := native.Job{At: time.Unix(10, 0), Target: native.Target{Key: native.Key{Revision: 1}}}
	var m matcher
	if !m.match(j, []playback{{kind: video}}) {
		t.Fatal("confirmed video")
	}
	for _, ps := range [][]playback{nil, {{kind: music}}, {{kind: image}}, {{kind: video}, {kind: video}}, {{kind: video}, {kind: music}}} {
		if m.match(j, ps) {
			t.Fatal("ambiguous or not video")
		}
	}
	p := playback{updated: 116444736100000000}
	if m.match(j, []playback{p}) {
		t.Fatal("not fullscreen")
	}
	j.Fullscreen = true
	if m.match(j, []playback{p}) || m.match(j, []playback{p}) {
		t.Fatal("no fresh progress")
	}
	p.position += 20000000
	p.updated += 10000000
	j.At = j.At.Add(time.Second)
	if !m.match(j, []playback{p}) {
		t.Fatal("normal 2x progress")
	}
	j.Revision++
	p.position += 10000000
	p.updated += 10000000
	j.At = j.At.Add(time.Second)
	if m.match(j, []playback{p}) {
		t.Fatal("changed window")
	}
	p.position += 500000000
	p.updated += 10000000
	j.At = j.At.Add(time.Second)
	if m.match(j, []playback{p}) {
		t.Fatal("seek")
	}
	p.kind = music
	if m.match(j, []playback{p}) {
		t.Fatal("audio fallback")
	}
}
