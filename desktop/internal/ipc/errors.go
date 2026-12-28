package ipc

import (
	"encoding/json"
	"errors"
)

// Error is the only error shape that crosses the pipe: a fixed code, whether
// a retry may help and a few named extra fields (02-ipc §6). It never
// carries system text, paths or echoed input.
type Error struct {
	Code  string
	Retry bool
	Extra map[string]any
}

func (e *Error) Error() string { return "ohmytai: " + e.Code }

// Enforce the wire allowlist at the boundary too. A mistakenly supplied
// cause, path or raw message must not cross either the pipe or Wails.
func (e *Error) safe() bool {
	switch e.Code {
	case CodeUnavailable:
		phase, _ := e.Extra["phase"].(string)
		if len(e.Extra) != 1 {
			return false
		}
		switch phase {
		case "starting", "consent_needed", "standby", "opening", "recording", "paused", "reconfiguring", "source_retry", "source_error", "storage_error", "recovery_needed", "config_error", "stopping":
			return true
		}
	case CodeConflict:
		if len(e.Extra) == 1 {
			return revision(e.Extra["statusRev"]) || revision(e.Extra["rev"]) || revision(e.Extra["correctionsRev"])
		}
		// A change of names says which of its two revisions it was made against.
		if _, ok := e.Extra["namesRev"]; ok {
			return len(e.Extra) == 2 && revision(e.Extra["rev"]) && revision(e.Extra["namesRev"])
		}
		_, ok := e.Extra["paused"].(bool)
		return len(e.Extra) == 2 && ok && revision(e.Extra["captureRev"])
	case CodeBadRequest, CodeForbidden, CodeNoApps, CodeBadDate, CodeZoneStale, CodeBusy, CodeTimeout, CodeTooLarge, CodeStorage, CodeIncompatible, CodeInternal, CodeInvalid, CodeDisconnected, CodeCanceled:
		return len(e.Extra) == 0
	}
	return false
}

func revision(v any) bool {
	const limit = 1 << 53
	switch n := v.(type) {
	case uint64:
		return n < limit
	case float64: // encoding/json round trip before Wails
		return n >= 0 && n < limit && float64(uint64(n)) == n
	}
	return false
}

// MarshalJSON flattens Extra next to code and retry.
func (e *Error) MarshalJSON() ([]byte, error) {
	if !e.safe() {
		return []byte(`{"code":"internal","retry":false}`), nil
	}
	m := map[string]any{"code": e.Code, "retry": e.Retry}
	for k, v := range e.Extra {
		m[k] = v
	}
	return json.Marshal(m)
}

func (e *Error) UnmarshalJSON(b []byte) error {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	code, ok := m["code"].(string)
	retry, valid := m["retry"].(bool)
	if !ok || !valid {
		return errProtocol
	}
	*e = Error{Code: code, Retry: retry}
	delete(m, "code")
	delete(m, "retry")
	if len(m) > 0 {
		e.Extra = m
	}
	if !e.safe() {
		return errProtocol
	}
	return nil
}

// Error codes (02-ipc §6) plus the desktop's own fixed additions.
const (
	CodeBadRequest   = "bad_request"
	CodeForbidden    = "forbidden"
	CodeUnavailable  = "unavailable"
	CodeConflict     = "conflict"
	CodeNoApps       = "no_apps"
	CodeBadDate      = "bad_date"
	CodeZoneStale    = "zone_stale"
	CodeBusy         = "busy"
	CodeTimeout      = "timeout"
	CodeTooLarge     = "too_large"
	CodeStorage      = "storage"
	CodeIncompatible = "incompatible"
	CodeInternal     = "internal"
	CodeInvalid      = "invalid"      // settings patch rejected by validation
	CodeDisconnected = "disconnected" // client side only
	CodeCanceled     = "canceled"     // client side only
)

func E(code string, retry bool) *Error { return &Error{Code: code, Retry: retry} }

func Unavailable(phase string) *Error {
	return &Error{Code: CodeUnavailable, Retry: false, Extra: map[string]any{"phase": phase}}
}

// ErrSquatted: a pipe name already exists (another process created it).
var ErrSquatted = errors.New("ipc: pipe name in use")
