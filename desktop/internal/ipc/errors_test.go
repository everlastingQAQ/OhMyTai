package ipc

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestWireErrorsUseOnlyKnownCodesAndTypedFields(t *testing.T) {
	var cases []*Error
	for _, code := range []string{CodeBadRequest, CodeForbidden, CodeNoApps, CodeBadDate, CodeZoneStale, CodeBusy, CodeTimeout, CodeTooLarge, CodeStorage, CodeIncompatible, CodeInternal, CodeInvalid, CodeDisconnected, CodeCanceled} {
		cases = append(cases, E(code, false), E(code, true))
	}
	cases = append(cases, Unavailable("paused"))
	for _, m := range []map[string]any{{"captureRev": uint64(0), "paused": true}, {"rev": uint64(1)<<53 - 1}, {"statusRev": uint64(7)}} {
		cases = append(cases, &Error{Code: CodeConflict, Extra: m})
	}
	for _, e := range cases {
		b, err := json.Marshal(e)
		var other Error
		if err != nil || json.Unmarshal(b, &other) != nil || other.Code != e.Code || other.Retry != e.Retry {
			t.Fatal(string(b), err)
		}
		roundTrip, err := json.Marshal(&other)
		if err != nil || !bytes.Equal(b, roundTrip) {
			t.Fatal(string(b), string(roundTrip), err)
		}
	}
	for _, e := range []*Error{
		E("untrusted", true), Unavailable("untrusted"),
		{Code: CodeBusy, Extra: map[string]any{"phase": "paused"}},
		{Code: CodeStorage, Extra: map[string]any{"path": "untrusted"}},
		{Code: CodeConflict, Extra: map[string]any{"rev": "untrusted"}},
		{Code: CodeConflict, Extra: map[string]any{"statusRev": 1.5}},
		{Code: CodeConflict, Extra: map[string]any{"rev": uint64(1) << 53}},
		{Code: CodeConflict, Extra: map[string]any{"captureRev": uint64(1), "paused": "untrusted"}},
		{Code: CodeConflict, Extra: map[string]any{"rev": uint64(1), "detail": "untrusted"}},
	} {
		b, err := json.Marshal(e)
		if err != nil || string(b) != `{"code":"internal","retry":false}` {
			t.Fatal(string(b), err)
		}
	}
	for _, msg := range []string{`{"code":"unknown","retry":false}`, `{"code":"storage","retry":false,"cause":"untrusted"}`, `{"code":"busy","retry":"false"}`} {
		if json.Unmarshal([]byte(msg), new(Error)) == nil {
			t.Fatal("unexpected error fields accepted")
		}
	}
}
