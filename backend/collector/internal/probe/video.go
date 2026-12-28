package probe

import (
	"context"
	"time"

	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

// Player answers whether the foreground application is playing video now, for
// a program known only by its identity.
type Player interface{ Playing(executable string) bool }

// quietBeforeAsking is how long input must have stopped before the player is
// asked. Until then the answer cannot change what is counted: an idle stretch
// this short is kept whole.
const quietBeforeAsking = 30 * time.Second

func quiet(s observe.Sample) bool {
	return time.Duration(uint32(s.Tick)-s.Input)*time.Millisecond >= quietBeforeAsking
}

// videos answers for both kinds of program on the one video worker, which
// bounds the wait and drops an answer for a window that has gone.
type videos struct {
	sessions Reader[bool]
	player   Player
}

func (v videos) Read(ctx context.Context, j native.Job) bool {
	if len(j.Program.MediaIDs) > 0 {
		return v.sessions.Read(ctx, j)
	}
	return v.player != nil && v.player.Playing(j.Program.Executable)
}

func (v videos) Reset() { v.sessions.Reset() }
