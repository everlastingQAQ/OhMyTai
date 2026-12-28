package supervisor

import (
	"context"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/pause"
	"ohmytai/desktop/internal/settings"
)

// Control carries both the request deadline/cancellation and the non-reusable
// connection lifetime. A new pipe connection cannot revive an old command.
type Control struct {
	sup                 *Supervisor
	request, connection context.Context
}

func (s *Supervisor) Control(request, connection context.Context) Control {
	return Control{s, request, connection}
}

func (c Control) expired() *ipc.Error {
	if c.sup.life.Err() != nil {
		return ipc.Unavailable(Stopping)
	}
	if c.connection.Err() != nil || c.request.Err() != nil {
		return ipc.E(ipc.CodeTimeout, false)
	}
	return nil
}

// Commands from the native tray share the supervisor's lifetime. Requests
// from the page always use Control with that pipe's own connection context.
func (s *Supervisor) local() Control { return s.Control(context.Background(), context.Background()) }
func (s *Supervisor) ConsentGrant(rev uint64, version int) (uint64, *ipc.Error) {
	return s.local().ConsentGrant(rev, version)
}
func (s *Supervisor) SetPaused(paused bool, rev uint64) (PauseResult, *ipc.Error) {
	return s.local().SetPaused(paused, rev)
}
func (s *Supervisor) PauseFor(choice pause.Choice, rev uint64) (PauseResult, *ipc.Error) {
	return s.local().PauseFor(choice, rev)
}
func (s *Supervisor) SettingsUpdate(rev uint64, patch Patch) (UpdateResult, *ipc.Error) {
	return s.local().SettingsUpdate(rev, patch)
}
func (s *Supervisor) Retry(rev uint64) (uint64, *ipc.Error) { return s.local().Retry(rev) }
func (s *Supervisor) DismissNotice(kind string, lost, unconfirmed int) (uint64, *ipc.Error) {
	return s.local().DismissNotice(kind, lost, unconfirmed)
}

func (c Control) call(f func() (any, *ipc.Error)) (any, *ipc.Error) {
	if e := c.expired(); e != nil {
		return nil, e
	}
	type output struct {
		v any
		e *ipc.Error
	}
	reply := make(chan output, 1)
	cmd := event{kind: "cmd", cmd: func() {
		if e := c.expired(); e != nil {
			reply <- output{nil, e}
			return
		}
		v, e := f()
		reply <- output{v, e}
	}}
	select {
	case c.sup.events <- cmd:
	case <-c.request.Done():
		return nil, c.expired()
	case <-c.connection.Done():
		return nil, c.expired()
	case <-c.sup.stopBegan:
		return nil, ipc.Unavailable(Stopping)
	}
	select {
	case r := <-reply:
		return r.v, r.e
	case <-c.request.Done():
		return nil, c.expired()
	case <-c.connection.Done():
		return nil, c.expired()
	case <-c.sup.stopBegan:
		return nil, ipc.Unavailable(Stopping)
	}
}

type pendingGrant struct {
	control Control
	saved   settings.Settings
	done    chan *ipc.Error
}

// A grant is saved paused, so that nothing left behind by one that is
// canceled or cut short can record. This saves the accepted one.
func (s *Supervisor) saveAccepted() {
	s.mu.Lock()
	set, unsafe := s.set.Clone(), s.storageUnsafe
	s.mu.Unlock()
	if !unsafe {
		if saved, err := s.save(set); err == nil {
			s.mu.Lock()
			s.set = saved
			s.mu.Unlock()
			s.clearUnsaved()
			return
		}
	}
	s.markUnsaved(false)
}

// A canceled save may already have replaced the file. Restore the last
// accepted preference with a fresh revision. A failed rollback leaves the
// previous safe preference in memory for retry and the run marker in place.
func (s *Supervisor) rollback(rev uint64) {
	s.mu.Lock()
	previous, unsafe := s.set.Clone(), s.storageUnsafe
	s.mu.Unlock()
	previous.Rev = rev
	var saved settings.Settings
	err := errUnsafeStorage
	if !unsafe {
		saved, err = s.save(previous)
	}
	s.mu.Lock()
	if err == nil {
		s.set = saved
	} else {
		s.set = previous
	}
	s.mu.Unlock()
	if err != nil {
		s.markUnsaved(true) // what is on disk was never accepted
	} else {
		s.clearUnsaved()
	}
	s.update(func(*Status) {}) // invalidate the revision used by the stale UI
}
