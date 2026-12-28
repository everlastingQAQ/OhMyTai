package bg

import (
	"sync"

	"ohmytai/desktop/internal/supervisor"
)

// What the background says about its own state, from a Status alone. Whether
// and how a text reaches the user is the caller's business.

// announcer decides what the tray says without a window being open: once
// about the start, and once each time recording stops on an error.
type announcer struct {
	mu            sync.Mutex
	fromUser      bool   // the window opens and tells about the start itself
	started, told bool   // told: of the error recording is stopped on now
	rev           uint64 // statuses arrive from several goroutines
	recovered     bool   // the recovery has been told
	overdue       bool   // told: a pause that could not be ended on time
	endless       uint64 // told: of this many ends that were lost
}

// lostEnd reports, once for each, that a pause has lost the end it was to
// have. It is worth knowing and no alarm: nothing records that should not.
func (a *announcer) lostEnd(st supervisor.Status) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if st.EndsLost <= a.endless {
		return false
	}
	a.endless = st.EndsLost
	return true
}

func (a *announcer) next(st supervisor.Status) string {
	l := st.Language
	switch st.Phase {
	// On the way somewhere: what it comes to is what gets said.
	case supervisor.Starting, supervisor.Standby, supervisor.Opening, supervisor.Reconfiguring, supervisor.SourceRetry, supervisor.Stopping:
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if st.StatusRev < a.rev {
		return ""
	}
	a.rev = st.StatusRev
	late := st.Overdue && !a.overdue
	a.overdue = st.Overdue
	if late {
		return overdueNotice.In(l)
	}
	if st.Recovered && !a.recovered {
		// Said first, and with it whatever else the start has to tell, such
		// as a pause that was held or settings that were reset.
		first := !a.started
		a.recovered, a.started, a.told = true, true, broken(st.Phase)
		notice := recoveredNotice.In(l)
		if first && !a.fromUser {
			notice = sentences(l, notice, recoveryNotice(st))
		}
		return notice
	}
	broken, first, told := broken(st.Phase), !a.started, a.told
	a.started, a.told = true, broken
	switch {
	case first && !a.fromUser:
		return startupNotice(st)
	case !first && broken && !told:
		return notRecording.In(l)
	}
	return ""
}

func broken(phase string) bool {
	switch phase {
	case supervisor.StorageError, supervisor.RecoveryNeed, supervisor.ConfigError, supervisor.SourceError:
		return true
	}
	return false
}

func recoveryNotice(st supervisor.Status) string {
	l := st.Language
	var exit, held, reset string
	if st.LastExit != nil && *st.LastExit != "ok" {
		exit = lastTime.In(l) + exitNotice(l, *st.LastExit, st.LastLost, st.LastUnconfirmed)
	}
	if st.Held && st.Phase == supervisor.Paused { // elsewhere there is no 继续
		held = unsavedPause.In(l)
	}
	if st.Settings == "reset" {
		reset = resetNotice.In(l)
	}
	return sentences(l, exit, held, reset)
}

// startupNotice says what happened and what recording does now. A pause the
// user made is not mentioned: it has nothing to do with how the run ended.
func startupNotice(st supervisor.Status) string {
	l := st.Language
	before := recoveryNotice(st)
	var now string
	switch {
	case broken(st.Phase):
		now = notRecording.In(l)
	case st.Unclean && st.Phase == supervisor.Recording:
		now = goesOn.In(l)
	}
	switch {
	case !st.Unclean || st.Held || (st.LastExit != nil && *st.LastExit != "ok"):
		return sentences(l, before, now) // the reason is already given
	case before == "" && now != "" && !broken(st.Phase):
		return sentences(l, uncleanAndThen.In(l), now)
	}
	return sentences(l, uncleanOnly.In(l), before, now)
}
