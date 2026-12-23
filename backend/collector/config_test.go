package collector

import (
	"ohmytai/backend/activity"
	"testing"
)

func TestFreezeAndValidateConfig(t *testing.T) {
	s, err := activity.Open(":memory:", activity.Rules{Apps: map[string]activity.Rule{"Browser": {}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	layout := &BrowserProfile{Normal: []Step{{Type: 50021, Class: "toolbar"}, {Type: 50000, ID: "verified-normal"}},
		Private: []Step{{Type: 50021, Class: "toolbar"}, {Type: 50000, ID: "verified-private"}}, Content: []Step{{Type: 50033, ID: "content"}}}
	cfg := Config{Programs: []Program{{Executable: "Chrome.exe", App: "Browser", Site: layout, MediaIDs: []string{"Chrome"}}}}
	catalog, err := compile(s, cfg)
	if err != nil {
		t.Fatal(err)
	}
	layout.Content[0].Type = 50030
	cfg.Programs[0].MediaIDs[0] = "changed"
	got := catalog["chrome.exe"]
	if !got.Browser || got.MediaIDs[0] != "Chrome" || got.Site.Content[0].Type != 50033 {
		t.Fatal("shared configuration")
	}
	if _, err := compile(s, cfg); err != ErrConfig {
		t.Fatal("traversal through a document")
	}
	cfg.Programs[0].Site = nil
	cfg.Programs = append(cfg.Programs, Program{Executable: "other.exe", App: "Browser", MediaIDs: []string{"changed"}})
	if _, err := compile(s, cfg); err != ErrConfig {
		t.Fatal("ambiguous source")
	}
}

func TestRejectUnencodableMarkers(t *testing.T) {
	s, err := activity.Open(":memory:", activity.Rules{Apps: map[string]activity.Rule{"Browser": {}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, bad := range []string{"id\x00", "\xff", "\xed\xa0\x80"} {
		for _, field := range []string{"class", "id"} {
			layout := &BrowserProfile{Normal: []Step{{Type: 50021, Class: "bar"}, {Type: 50000, ID: "normal"}},
				Private: []Step{{Type: 50021, Class: "bar"}, {Type: 50000, ID: "private"}}, Content: []Step{{Type: 50033, ID: "content"}}}
			if field == "class" {
				layout.Private[0].Class = bad
			} else {
				layout.Private[1].ID = bad
			}
			cfg := Config{Sites: true, Programs: []Program{{App: "Browser", Executable: "chrome.exe", Site: layout}}}
			if _, err := compile(s, cfg); err != ErrConfig {
				t.Fatal("malformed profile accepted")
			}
		}
	}
}
