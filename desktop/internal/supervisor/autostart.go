package supervisor

import "ohmytai/desktop/internal/ipc"

// Read-only at startup. A mismatch is visible until an explicit user
// action verifies both sides. Never turn on a login item during recovery.
func (s *Supervisor) autostartState(want bool) string {
	if s.d.ReadAutostart == nil { // synthetic implementations
		return ""
	}
	on, err := s.d.ReadAutostart()
	if err != nil {
		return "unknown"
	}
	if on != want {
		return "mismatch"
	}
	return ""
}

// The caller has persisted the user's choice. Only this explicit command
// may change Run. Check both the operation and its result; compensate a
// partial failure and report any remaining difference instead of hiding it.
func (c Control) applyAutostart(previous, want bool, rev uint64) *ipc.Error {
	s := c.sup
	// A saved preference does not prove the Run entry currently exists.
	// Never create a login item as compensation for a failed disable or
	// for a canceled repair of an absent entry. Recheck just before writing.
	before := s.autostartState(true)
	if want && before == "unknown" {
		s.rollback(rev)
		s.update(func(st *Status) { st.AutostartState = "unknown" })
		return ipc.E(ipc.CodeStorage, true)
	}
	wasOn := s.d.ReadAutostart != nil && before == ""
	if revoked := c.expired(); revoked != nil {
		s.rollback(rev)
		return revoked
	}
	err := s.d.Autostart(want)
	state := s.autostartState(want)
	// Once the registry change has committed, a normal host stop joins
	// the command. A canceled UI request must not leave a new login item.
	revoked := c.expired()
	if err == nil && state == "" && c.request.Err() == nil && c.connection.Err() == nil {
		return nil
	}
	rollbackFailed := false
	if wasOn != want && (!wasOn || previous) && (s.d.ReadAutostart == nil || s.autostartState(wasOn) != "") {
		rollbackFailed = s.d.Autostart(wasOn) != nil
	}
	s.rollback(rev)
	actual := s.autostartState(previous)
	if rollbackFailed && s.d.ReadAutostart == nil {
		actual = "unknown"
	}
	s.update(func(st *Status) { st.AutostartState = actual })
	if revoked != nil {
		return revoked
	}
	return ipc.E(ipc.CodeStorage, true)
}
