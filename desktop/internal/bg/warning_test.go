package bg

import (
	"strings"
	"testing"

	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/tray"
	"ohmytai/desktop/internal/uiproc"
)

// Tray balloons can be missed. The details must still be available
// on demand, also when the page cannot start.
func TestStatusWindowSeparatesPreviousAndCurrentWarnings(t *testing.T) {
	reason := "write_failed"
	st := supervisor.Status{
		Phase: supervisor.Paused, Paused: true, Consent: true, Unclean: true,
		LastExit: &reason, LastLost: 2, LastUnconfirmed: 4, Read: "ok", IPC: "ok",
		Write: supervisor.WriteView{State: "verifying", Near: true, Lost: 3, Unconfirmed: 5},
	}
	body := func() string { return tray.StatusText(viewOf(st, uiproc.Snapshot{})) }
	text := body()
	for _, part := range []string{"上次运行", "丢失 2 秒", "4 秒尚未确认", "丢失 3 秒", "5 秒尚未确认", "正在核验", "缓冲区即将填满"} {
		if !strings.Contains(text, part) {
			t.Errorf("missing %q in %s", part, text)
		}
	}
	st.Write.Full = true
	if s := body(); !strings.Contains(s, "缓冲区已满") || strings.Contains(s, "即将填满") || strings.Contains(s, "磁盘空间不足") {
		t.Error(s)
	}
	st.Write.Class = "full"
	if s := body(); !strings.Contains(s, "磁盘空间不足") {
		t.Error(s)
	}
	st.LastExit, st.LastLost, st.LastUnconfirmed = nil, 0, 0
	st.Unclean, st.Paused, st.Consent, st.Phase, st.Settings = false, true, false, supervisor.ConsentNeeded, "reset"
	if s := body(); strings.Contains(s, "上次运行") || !strings.Contains(s, "重新同意") {
		t.Error(s)
	}
}

func TestTrayFollowsDismissedWriteLoss(t *testing.T) {
	st := supervisor.Status{Phase: supervisor.Recording, Write: supervisor.WriteView{State: "ok", Lost: 3, Unconfirmed: 1}}
	v := viewOf(st, uiproc.Snapshot{})
	if !v.WriteBad || v.Lost != 3 || v.Unconfirmed != 1 {
		t.Fatal(v)
	}
	st.SeenLost, st.SeenUnconfirmed = 3, 1
	v = viewOf(st, uiproc.Snapshot{})
	if v.WriteBad || v.Lost != 0 || v.Unconfirmed != 0 {
		t.Fatal("dismissed loss still shown", v)
	}
	st.Write.Lost = 5
	v = viewOf(st, uiproc.Snapshot{})
	if !v.WriteBad || v.Lost != 5 || v.Unconfirmed != 1 {
		t.Fatal("new loss not shown with totals", v)
	}
	st.SeenLost, st.Write.Delayed = 5, true
	v = viewOf(st, uiproc.Snapshot{})
	if !v.WriteBad || v.Lost != 5 || v.Unconfirmed != 1 {
		t.Fatal("live write fault must keep showing totals", v)
	}
}
