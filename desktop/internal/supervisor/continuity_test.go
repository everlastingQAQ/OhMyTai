package supervisor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/settings"
)

func TestUnknownFocusDoesNotInheritEitherNeighbour(t *testing.T) {
	l := newLab(t, "")
	l.grant()
	l.ids = map[uint32]appid.Identity{
		1: appid.Classic("Alpha.exe", "", ""),
		2: appid.Classic("Beta.exe", "", ""),
		3: {}, // unable to read process evidence
		4: appid.Classic("Unstable.exe", "Synthetic", "Unstable"),
		5: appid.Classic("ApplicationFrameHost.exe", "", ""),
	}
	// One anonymous baseline, then two known apps with an empty foreground,
	// a failed identity read, a lost owner check and a shared host between.
	l.pushFrame(-1, 0, nil)
	for sec := 0; sec <= 240; sec++ {
		pid := uint32(1)
		switch {
		case sec >= 180:
			pid = 2
		case sec >= 150:
			pid = 5
		case sec >= 120:
			pid = 4
		case sec >= 90:
			pid = 3
		case sec >= 60:
			pid = 0
		}
		l.pushFrame(sec, pid, func(step *replayStep) { step.sample.Invalid = pid == 4 })
	}
	l = restart(t, l)
	d := l.read("2026-12-01")
	// The pinned clock requires an input baseline after every stop. The
	// first reading (0 and 180) is anonymous, and the next 59 contiguous
	// seconds on either side have a provably fresh input.
	if len(l.view().Apps) != 2 || sum(d, "Alpha") != 59 || sum(d, "Beta") != 59 || d.Snapshot.Unified.TotalSeconds != 118 {
		t.Fatal("focus did not stop cleanly", d.Snapshot.AppsRanking, l.view())
	}
	var unknown int
	for _, s := range d.Snapshot.Details {
		if s.Reason != activity.ReasonUnknown {
			continue
		}
		first := max(0, int(s.Start.Sub(at).Seconds()))
		end := min(240, int(s.End.Sub(at).Seconds()))
		if first < end {
			if !(first == 0 && end == 1 || first >= 60 && end <= 181) {
				t.Fatal("wrong unknown boundary", first, end)
			}
			unknown += end - first
		}
	}
	if unknown != 122 {
		t.Fatal("wrong unknown seconds", unknown)
	}
	for _, s := range d.Snapshot.Unified.Timeline {
		if s.Start.Before(at.Add(180*time.Second)) && s.End.After(at.Add(60*time.Second)) {
			t.Fatal("reattributed gap", s)
		}
	}
	l.close()
	checkMarkers(t, l.dir, "Unstable.exe", "ApplicationFrameHost.exe")
	t.Log("T12 estimated_foreground=60+60 credited=59+59 empty=30 denied=30 focus_changed=30 ambiguous_frame=30 unknown=122 input_baselines=2 nominal_loss=2 missing_eligible=0 misattributed=0")
}

func TestUnresolvedNamesakeAndPreciseIdentities(t *testing.T) {
	l := newLab(t, "")
	l.grant()
	a := appid.Classic("Shared.exe", "One", "Viewer")
	b := appid.Classic("Shared.exe", "Two", "Viewer")
	weak := appid.Classic("Shared.exe", "", "")
	l.ids = map[uint32]appid.Identity{1: a, 2: b, 3: weak, 4: weak}
	var order []uint32
	for _, pid := range []uint32{1, 2, 3, 4} {
		order = append(order, repeat(pid, 30)...)
	}
	l.runAt(0, order)
	l = restart(t, l)
	d := l.read("2026-12-01")
	v := l.view()
	if len(v.Apps) != 3 || len(d.Targets) != 3 || d.Snapshot.Unified.TotalSeconds != 120 {
		t.Fatal("unexpected namesake count", v)
	}
	seconds := map[string]int64{}
	for _, row := range v.Apps {
		seconds[row.ID] = sum(d, row.Name)
	}
	if seconds[a.ID] != 30 || seconds[b.ID] != 30 || seconds[weak.ID] != 60 {
		t.Fatal("namesake misattribution", seconds)
	}
	l.policy("exclude", weak)
	l.ids = map[uint32]appid.Identity{1: a, 2: b, 3: weak, 4: weak}
	l.runAt(130, order)
	l = restart(t, l)
	d = l.read("2026-12-01")
	if len(l.view().Apps) != 3 || d.Snapshot.Unified.TotalSeconds != 120 {
		t.Fatal("weak exclusion bypassed")
	}
	l.close()
	t.Log("T08 precise_two_apps=30+30 precise_merges=0 weak_evidence_two_processes_one_row=60 unresolved_pairs=1 basename_exclusion_stopped=120 leakage=0")
}

func TestCleanV1ScopeCannotGrowOnUpgrade(t *testing.T) {
	dir := t.TempDir()
	raw := `{"version":1,"rev":8,"consent":{"granted":true,"at":"2026-12-01T00:00:00Z","textVersion":2},"paused":false,"autostart":false,"sites":{"enabled":false},"apps":[{"exe":"one.exe","name":"自定名称","category":"Study","policy":"Standard","source":"user"}],"domains":[]}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if err := (settings.State{Dir: filepath.Join(dir, "state")}).WriteLastExit(settings.LastExit{Reason: "ok", At: at.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	l := newLab(t, dir)
	l.waitPhase(Recording)
	if v := l.view(); v.Mode != settings.Selected || v.Consent.TextVersion != 2 || v.Paused {
		t.Fatal(v)
	}
	l.ids = map[uint32]appid.Identity{
		1: appid.Classic("ONE.exe", "Synthetic", "One"),
		2: appid.Classic("PrivateNew.exe", "Synthetic", "Other"),
	}
	l.runAt(0, append(repeat(1, 60), repeat(2, 60)...))
	l = restart(t, l)
	v := l.view()
	d := l.read("2026-12-01")
	if v.Paused || v.Mode != settings.Selected || len(v.Apps) != 1 || !strings.EqualFold(v.Apps[0].Exe, "one.exe") || v.Apps[0].Category != "Study" || sum(d, "自定名称") != 60 || d.Snapshot.Unified.TotalSeconds != 60 {
		t.Fatal(v, d.Snapshot.AppsRanking)
	}
	l.close()
	checkMarkers(t, l.dir, "PrivateNew.exe", appid.Classic("PrivateNew.exe", "Synthetic", "Other").ID)
	t.Log("T02 clean_upgrade_paused=false mode=selected consent_text=2 retained=60 out_of_scope=0 disk_leak=0")
}
