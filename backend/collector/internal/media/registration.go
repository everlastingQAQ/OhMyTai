package media

import "sync/atomic"

// One process-lifetime slot per static WinRT delegate. A provider can retain
// a handler even after a failed removal. Never hand it another registration
// for that event, including across Reset, reader replacement and host restart
// of collection in the same process. Periodic reads remain available.
type registration struct{ state atomic.Uint32 }

const (
	available uint32 = iota
	subscribed
	disabled
)

func (r *registration) reserve() bool { return r.state.CompareAndSwap(available, subscribed) }
func (r *registration) active() bool  { return r.state.Load() == subscribed }
func (r *registration) finish(removed bool) {
	if removed {
		r.state.Store(available)
	} else {
		r.state.Store(disabled)
	}
}
