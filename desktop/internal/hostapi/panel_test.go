package hostapi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/supervisor"
)

// capture.setPaused says for how long; only a pause has a length.
func TestPauseForALength(t *testing.T) {
	h := start(t, true, time.UTC)
	h.waitPhase(supervisor.Recording)
	page := h.dial(ipc.RoleUI)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rev := h.sup.Status().CaptureRev
	for _, bad := range []map[string]any{
		{"paused": false, "for": "1h"},
		{"paused": true, "for": ""},
		{"paused": true, "for": "2h"},
		{"paused": true, "for": 60},
	} {
		bad["baseRev"] = rev
		if _, e := page.Call(ctx, "capture.setPaused", bad); e == nil || e.Code != ipc.CodeBadRequest {
			t.Fatal(bad, e)
		}
	}
	raw, e := page.Call(ctx, "capture.setPaused", map[string]any{"paused": true, "baseRev": rev, "for": "tomorrow"})
	var out supervisor.PauseResult
	if e != nil || json.Unmarshal(raw, &out) != nil || !out.Paused || out.Resumes != "明天" {
		t.Fatal(out, e)
	}
}
