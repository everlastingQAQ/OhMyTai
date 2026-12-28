package tray

import (
	"slices"
	"testing"
	"time"
	"unicode/utf16"
)

func ids(items []Item) []int {
	var out []int
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func has(items []Item, id int) bool {
	for _, it := range items {
		if it.ID == id {
			return true
		}
	}
	return false
}

func TestMenuByPhase(t *testing.T) {
	m := MenuItems(View{Phase: "consent_needed"})
	if m[0].Text != "开始记录…" || has(m, CmdPause) || has(m, CmdResume) {
		t.Fatalf("consent menu %+v", m)
	}
	if m := MenuItems(View{Phase: "recording"}); has(m, CmdResume) || has(m, CmdRetry) || len(m[1].Sub) != 4 || !has(m[1].Sub, CmdPause) {
		t.Fatalf("recording %v", ids(m))
	}
	if m := MenuItems(View{Phase: "paused"}); !has(m, CmdResume) {
		t.Fatalf("paused %v", ids(m))
	}
	if m := MenuItems(View{Phase: "storage_error", Code: "close_failed"}); has(m, CmdRetry) {
		t.Fatal("close_failed must not offer retry")
	}
	if m := MenuItems(View{Phase: "storage_error", Code: "write"}); !has(m, CmdRetry) {
		t.Fatal("storage_error offers retry")
	}
	m = MenuItems(View{Phase: "stopping"})
	for _, it := range m {
		if (it.ID == CmdExit || it.ID == CmdOpen) && it.Enabled {
			t.Fatal("stopping disables open and exit")
		}
	}
}

func TestVerificationFailureDoesNotClaimMissingRuntime(t *testing.T) {
	v := View{Phase: "consent_needed", WebView2Failed: true}
	items := StatusButtons(v, false)
	if !has(items, CmdExit) || has(items, CmdDownload) || !has(items, CmdOpen) {
		t.Fatal(items)
	}
	if s := StatusText(v); !contains(s, "无法核验") || !contains(s, "不会记录") || contains(s, "未检测到") {
		t.Fatal(s)
	}
	if s := Label(View{Phase: "storage_error", Code: "datadir"}); !contains(s, "权限") {
		t.Fatal(s)
	}
}

func TestStatusButtons(t *testing.T) {
	b := StatusButtons(View{Phase: "recording", WebView2OK: true}, true)
	if has(b, CmdExit) || has(b, CmdDownload) || !has(b, CmdClose) {
		t.Fatalf("tray ok %v", ids(b))
	}
	b = StatusButtons(View{Phase: "consent_needed", WebView2OK: false, UIStuck: true, UIKillID: 123}, false)
	if !has(b, CmdExit) || !has(b, CmdDownload) || !has(b, CmdKill) {
		t.Fatalf("tray down %v", ids(b))
	}
	if s := StatusText(View{Phase: "consent_needed"}); !contains(s, "不会记录") {
		t.Fatal(s)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestTooltipFits(t *testing.T) {
	phases := []string{"starting", "consent_needed", "opening", "recording", "paused", "reconfiguring", "standby",
		"source_retry", "source_error", "storage_error", "recovery_needed", "config_error", "stopping"}
	for _, p := range phases {
		for _, stop := range []string{"", "reads", "saving", "releasing", "failed"} {
			v := View{Phase: p, Stop: stop, WriteBad: true, ReadStalled: true, SettingsBad: true}
			tip := Tooltip(v)
			if n := len(utf16.Encode([]rune(tip))); n > 127 {
				t.Fatalf("%s/%s tooltip %d units", p, stop, n)
			}
			if Label(v) == p && p != "" {
				t.Errorf("phase %s has no label", p)
			}
		}
	}
}

func TestActionsUseDisplayedView(t *testing.T) {
	v := View{Phase: "paused", CaptureRev: 9, StatusRev: 10, UIStuck: true, UIKillID: 11}
	seen := []uint64{}
	record := func(rev uint64) { seen = append(seen, rev) }
	var lengths []string
	cb := Callbacks{Pause: func(rev uint64, choice string) { record(rev); lengths = append(lengths, choice) }, Resume: record, Retry: record, KillUI: record}
	shown := v
	v.CaptureRev, v.StatusRev, v.UIKillID = 19, 20, 21
	cb.control(CmdResume, shown)
	shown.Phase = "recording"
	cb.control(CmdPause, shown)
	shown.Phase = "source_error"
	cb.control(CmdRetry, shown)
	cb.control(CmdKill, shown)
	if len(seen) != 4 || seen[0] != 9 || seen[1] != 9 || seen[2] != 10 || seen[3] != 11 {
		t.Fatal(seen)
	}
	for _, id := range []int{CmdPauseHalf, CmdPauseHour, CmdPauseTomorrow} {
		cb.control(id, View{Phase: "recording"})
	}
	if !slices.Equal(lengths, []string{"", "30m", "1h", "tomorrow"}) {
		t.Fatal(lengths)
	}
	if has(StatusButtons(View{UIStuck: true}, false), CmdKill) {
		t.Fatal("cannot kill an unclaimed window")
	}
	items := StatusButtons(View{Phase: "consent_needed", WebView2OK: true}, false)
	if !has(items, CmdOpen) || !has(items, CmdExit) {
		t.Fatal("no native consent/exit fallback")
	}
}

func TestMessageDeadlineIncludesEarlierWorkAndBlockedManager(t *testing.T) {
	deadline := time.Now().Add(80 * time.Millisecond)
	in, release := make(chan time.Time, 1), make(chan struct{})
	defer close(release)
	cb := Callbacks{EndSession: func(end time.Time) { in <- end; <-release }}
	time.Sleep(35 * time.Millisecond)
	done := make(chan struct{})
	go func() { cb.shutdown(deadline); close(done) }()
	select {
	case got := <-in:
		if !got.Equal(deadline) {
			t.Fatal("reset deadline")
		}
	case <-time.After(150 * time.Millisecond):
		t.Fatal("callback not called")
	}
	select {
	case <-done:
		if time.Now().Before(deadline) {
			t.Fatal("lost budget")
		}
	case <-time.After(150 * time.Millisecond):
		t.Fatal("handler blocked")
	}
}

func TestTrayRetryDelayAndIPCFailure(t *testing.T) {
	for i, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		if d := retryDelay(i); d != want*time.Second {
			t.Fatal(i, d)
		}
	}
	v := View{Phase: "recording", IPCFailed: true, WebView2OK: true}
	if !contains(StatusText(v), "通信异常") || !contains(Tooltip(v), "通信异常") {
		t.Fatal(StatusText(v))
	}
}

func TestTooltipSaysTodayAndPause(t *testing.T) {
	for want, v := range map[string]View{
		"OhMyTai · 正在记录 · 今天 5 小时 42 分":     {Phase: "recording", Today: "5 小时 42 分"},
		"OhMyTai · 已暂停，18:03 继续 · 今天 12 分钟": {Phase: "paused", Resumes: "18:03", Today: "12 分钟"},
		"OhMyTai · 已暂停，明天继续":                {Phase: "paused", Resumes: "明天"},
		"OhMyTai · 已暂停":                     {Phase: "paused"},
		"OhMyTai · 已暂停，12月26日继续 · 设置未保存":    {Phase: "paused", Resumes: "12月26日", SettingsBad: true},
	} {
		if got := Tooltip(v); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A third row of buttons makes the window higher, so that none is clipped.
func TestStatusHeightHoldsEveryRow(t *testing.T) {
	v := View{Phase: "recording", UIStuck: true, UIKillID: 1}
	places := PlaceButtons(StatusButtons(v, false))
	last := places[len(places)-1]
	// The caption and the frame take under 40 of the height.
	if last.Y != 302 || StatusHeight(places) != 393 || last.Y+30 > StatusHeight(places)-40 {
		t.Fatal(places, StatusHeight(places))
	}
	if two := PlaceButtons(StatusButtons(View{Phase: "recording", WebView2OK: true}, false)); StatusHeight(two) != 355 {
		t.Fatal(two)
	}
}
