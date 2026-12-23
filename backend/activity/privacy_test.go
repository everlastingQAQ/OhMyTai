package activity_test

import (
	"bytes"
	"log"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	a "ohmytai/backend/activity"
)

func TestRuleOverrides(t *testing.T) {
	rules := exampleRules()
	rules.Apps["Browser"] = a.Rule{Policy: a.InputOnly, Category: a.Work}
	rules.Domains["video.example"] = a.Rule{Policy: a.Standard, Category: a.Entertainment}
	rules.Domains["input.example"] = a.Rule{Policy: a.InputOnly}
	s := openStore(t, ":memory:", rules)
	// The store owns an immutable copy of the approved configuration.
	clear(rules.Apps)
	clear(rules.Domains)
	movie := site(0, 600, "VIDEO.EXAMPLE.")
	movie.App, movie.State = "browser", a.ForegroundVideo
	ignored := site(600, 700, "learn.example")
	ignored.State = a.ForegroundVideo // category alone inherits the app policy
	inputOnly := event(700, 800, a.Idle)
	inputOnly.Domain = "input.example"
	record(t, s, movie, ignored, inputOnly, site(800, 840, "learn.example"), site(840, 860, ""))
	r := checkDay(t, s, morning, a.Unified, 660)
	if !maps.Equal(r.CategorySeconds, map[a.Category]int64{a.Entertainment: 600, a.Study: 40, a.Work: 20}) {
		t.Fatal("rule precedence or immutable snapshot failed")
	}
}

func TestNoSensitiveDetails(t *testing.T) {
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)

	dir := t.TempDir()
	path := filepath.Join(dir, "test.sqlite")
	rules := exampleRules()
	rules.Apps["PrivateTool"] = a.Rule{Policy: a.Exclude}
	rules.Domains["private.example"] = a.Rule{Policy: a.Exclude}
	rules.Domains["child.private.example"] = a.Rule{Policy: a.Standard}
	s := openStore(t, path, rules)
	paused := site(0, 60, "https://input-marker.example/typed-marker")
	paused.State, paused.App = a.Paused, "Window Title Marker"
	private := site(60, 120, "learn.example")
	private.App = "PrivateTool"
	record(t, s, site(0, 60, "masked.example"), paused, private,
		site(120, 180, "private.example"), site(180, 240, "CHILD.PRIVATE.EXAMPLE."),
		site(240, 300, "later-masked.example"))
	record(t, s, event(240, 300, a.Paused))
	record(t, s, site(0, 300, "replayed.example"))
	checkDay(t, s, morning, a.Unified, 0)
	for _, invalid := range []string{
		"Window Title Marker", "https://input-marker.example/typed-marker", "host.example/path-marker",
		"C:\\path-marker\\app.exe", "name@host.example", "host.example:443", "host.example?query-marker",
		"host.example#fragment-marker", "a..invalid", "bad-.example", "127.0.0.1", "host.example\n",
	} {
		badApp := event(300, 360, a.Active)
		badApp.App = invalid
		for _, v := range []a.Event{site(300, 360, invalid), badApp} {
			if s.Record(t.Context(), v) != a.ErrEvent {
				t.Fatal("invalid metadata accepted or echoed")
			}
		}
	}
	if _, err := a.Open(filepath.Join(dir, "missing-marker", "data.sqlite"), rules); err != a.ErrStorage {
		t.Fatal("storage error should not expose the path")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if logs.Len() != 0 {
		t.Fatal("unexpected logging")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"marker", ".example", "privatetool", "browser", "editor", "https://"} {
			if bytes.Contains(bytes.ToLower(data), []byte(marker)) {
				t.Fatal("sensitive marker found in database or sidecar")
			}
		}
	}
}

func TestRejectUnsafeRulesAndDatabaseOptions(t *testing.T) {
	for _, r := range []a.Rules{
		{Apps: map[string]a.Rule{"Editor": {}, "editor": {}}},
		{Apps: map[string]a.Rule{"C:\\programs\\app.exe": {}}},
		{Apps: map[string]a.Rule{"Editor": {Category: "Window Title Marker"}}},
		{Domains: map[string]a.Rule{"example.test/path": {}}},
		{Domains: map[string]a.Rule{"example.test": {}, "EXAMPLE.test.": {}}},
		{Domains: map[string]a.Rule{"example.test": {Policy: a.Policy(99)}}},
	} {
		if _, err := a.Open(":memory:", r); err != a.ErrRules {
			t.Fatal("unsafe or ambiguous rule accepted")
		}
	}
	for _, path := range []string{"", ":memory:?_pragma=secure_delete(OFF)", "file::memory:"} {
		if _, err := a.Open(path, a.Rules{}); err != a.ErrStorage {
			t.Fatal("unsafe database option accepted")
		}
	}
}

func TestNameLimitBeforeFolding(t *testing.T) {
	for _, suffix := range []string{"", ".ExE"} {
		name := strings.Repeat("İ", 48) + suffix
		s := openStore(t, ":memory:", a.Rules{Apps: map[string]a.Rule{name: {}}})
		record(t, s, a.Event{Start: at(0), End: at(1), State: a.Active, App: strings.ToLower(name)})
		r := checkDay(t, s, morning, a.Unified, 1)
		if r.Timeline[0].App != name {
			t.Fatal("lost the original 96-byte display name")
		}
		if _, err := a.Open(":memory:", a.Rules{Apps: map[string]a.Rule{"İ" + name: {}}}); err != a.ErrRules {
			t.Fatal("accepted a 98-byte display name")
		}
	}
}
