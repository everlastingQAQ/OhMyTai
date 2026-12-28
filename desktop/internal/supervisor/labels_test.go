package supervisor

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/settings"
)

func TestLegacyHistoricalNameCollisionAndMissingCatalog(t *testing.T) {
	cfg := authorizedScope()
	id := appid.Classic("New.exe", "Publisher", "Product")
	current := settings.App{ID: id.ID, Exe: id.Exe, Name: "旧名称", Category: "Study", Policy: "Standard", Source: "catalog"}
	cfg.Apps = []settings.App{current}
	orphan := "OMT-" + appid.Package("Example_Family!Photo", "").ID
	rules := rulesFor(cfg)
	rules.Apps["旧名称"] = activity.Rule{Category: activity.Work}
	rules.Apps[orphan] = activity.Rule{Category: activity.Other}
	store, err := activity.Open(":memory:", rules)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i, app := range []string{current.StorageKey(), "旧名称", orphan} {
		start := at.Add(time.Duration(i) * time.Minute)
		if err = store.Record(t.Context(), activity.Event{Start: start, End: start.Add(time.Minute), App: app, State: activity.Active}); err != nil {
			t.Fatal(err)
		}
	}
	d, err := dayview.ReadDay(t.Context(), store, "2026-12-01", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	newRegistry(cfg, nil, nil).relabel(&d)
	if len(d.Targets) != 3 || len(d.Snapshot.Unified.Timeline) != 3 || d.Snapshot.Unified.TotalSeconds != 180 || sum(d, "旧名称") != 60 || sum(d, "旧名称 历史") != 60 {
		t.Fatal(d.Targets, d.Snapshot.AppsRanking)
	}
	var ordered []string
	for i, p := range d.Snapshot.Unified.Timeline {
		if strings.HasPrefix(p.App, "OMT-") || d.Targets[d.Keys.Unified[i]].Name != p.App || d.Targets[d.Keys.Apps[i]].Name != p.App || !settings.ValidName(p.App) {
			t.Fatal("identity leaked or split", i)
		}
		if i == 2 && !strings.HasPrefix(p.App, "未命名应用 ") {
			t.Fatal(p.App)
		}
		ordered = append(ordered, d.Targets[i].Name)
		if d.Targets[i] != d.Snapshot.AppsRanking[i].Target || d.Targets[i] != d.Snapshot.Unified.Ranking[i].Target {
			t.Fatal("tie order mismatch")
		}
	}
	if !slices.IsSorted(ordered) {
		t.Fatal(ordered)
	}
	raw, err := dayview.ReadDay(t.Context(), store, "2026-12-01", time.UTC)
	if err != nil || sum(raw, orphan) != 60 || sum(raw, current.StorageKey()) != 60 || sum(raw, "旧名称") != 60 {
		t.Fatal("history rewritten")
	}
	t.Log("T02/T15 distinct_legacy_labels=3 missing_metadata_fallback=1 leaked_storage_keys=0 rewritten_history=0")
}

// Two names of the history that differ by case stay themselves, whichever of
// them a day has; only a current name makes an old one give way.
func TestOldNamesDifferingByCaseKeepThemselves(t *testing.T) {
	r := &registry{labels: map[string]string{"OMT-x": "Editor"}}
	both := []activity.Target{{Kind: "app", Name: "QQ"}, {Kind: "app", Name: "qq"}, {Kind: "app", Name: "editor"}}
	if got := r.names(both); len(got) != 1 || got["editor"] != "editor 历史" {
		t.Errorf("names = %q", got)
	}
}
