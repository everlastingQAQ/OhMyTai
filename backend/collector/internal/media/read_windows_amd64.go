package media

import (
	"context"
	"unsafe"

	"ohmytai/backend/collector/internal/com"
	"ohmytai/backend/collector/internal/native"
)

// Reader lives on one MTA thread. Enumerate GetSessions, never the
// system-selected current session. A partial enumeration cannot prove uniqueness.
type Reader struct {
	manager            *com.Object
	sessions, playback subscription
	progress           matcher
	identity           *com.Object
}

func (r *Reader) Reset() {
	r.playback.clear()
	r.sessions.clear()
	r.manager.Release()
	r.identity.Release()
	*r = Reader{}
}

func (r *Reader) Read(ctx context.Context, j native.Job) bool {
	defer com.Interruptible(ctx)()
	if r.manager == nil {
		r.manager = manager(ctx)
		if r.manager == nil {
			return false
		}
		r.sessions.watch(r.manager, 10, &sessionsChanged)
	}
	vector := r.manager.Get(7)
	if vector == nil {
		r.Reset()
		return false
	}
	defer vector.Release()
	n, ok := vector.Int(7)
	if !ok || n < 0 || n > 32 {
		r.Reset()
		return false
	}
	var playing []playback
	var selected *com.Object
	defer func() { selected.Release() }()
	for i := int32(0); i < n; i++ {
		if ctx.Err() != nil {
			r.Reset()
			return false
		}
		var session *com.Object
		if !vector.Call(6, uintptr(i), uintptr(unsafe.Pointer(&session))) || session == nil {
			r.Reset()
			return false
		}
		match, ok := matches(session, j.Program.MediaIDs)
		if match && ok {
			var p playback
			var live bool
			p, live, ok = status(session, j.Fullscreen)
			if live {
				playing = append(playing, p)
				if p.kind == absent && j.Fullscreen {
					// COM object identity, never title or artist, ties two
					// progress updates to the same playing session.
					var id *com.Object
					if !session.Call(0, uintptr(unsafe.Pointer(&unknown)), uintptr(unsafe.Pointer(&id))) || id == nil {
						ok = false
					}
					if id != r.identity {
						r.progress = matcher{}
					}
					r.identity.Release()
					r.identity = id
				}
			}
			// Transfer the enumerator's reference to the one selected session.
			// Prefer the playing session over a paused match.
			if selected == nil || live {
				selected.Release()
				selected, session = session, nil
			}
		}
		session.Release()
		if !ok || len(playing) > 1 {
			r.Reset()
			return false
		}
	}
	if ctx.Err() != nil || !j.Current(j.Key) {
		r.Reset()
		return false
	}
	if len(playing) != 1 || playing[0].kind != absent || !j.Fullscreen {
		r.identity.Release()
		r.identity = nil
	}
	// Reuse a stable interface pointer, or remove the old handler before
	// subscribing to the new one. The timer covers missed/disabled events.
	r.playback.watch(selected, 27, &playbackChanged)
	return r.progress.match(j, playing)
}

func status(session *com.Object, fullscreen bool) (playback, bool, bool) {
	info := session.Get(9) // GetPlaybackInfo
	if info == nil {
		return playback{}, false, false
	}
	defer info.Release()
	state, ok := info.Int(7)
	if !ok || state != 4 {
		return playback{}, false, ok
	}
	var optional *com.Object
	if !info.Call(8, uintptr(unsafe.Pointer(&optional))) {
		return playback{}, false, false
	}
	if optional != nil {
		defer optional.Release()
		value, ok := optional.Int(6) // IReference<MediaPlaybackType>.Value
		if !ok || value < 1 || value > 3 {
			return playback{}, false, false
		}
		return playback{kind: kind(value)}, true, true
	}
	var p playback
	if fullscreen {
		t := session.Get(8)
		if t == nil {
			return playback{}, false, false
		}
		defer t.Release()
		if !t.Call(10, uintptr(unsafe.Pointer(&p.position))) || !t.Call(11, uintptr(unsafe.Pointer(&p.updated))) {
			return playback{}, false, false
		}
	}
	return p, true, true
}
