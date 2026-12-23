package collector_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
)

func TestInconsistentSourcesAreAnonymous(t *testing.T) {
	for _, restricted := range []bool{false, true} {
		r := rules()
		if restricted {
			r.Domains = map[string]activity.Rule{"deny.example": {Policy: activity.Exclude}}
		}
		dir := t.TempDir()
		s := open(t, filepath.Join(dir, "db"), r)
		cases := []struct {
			browser bool
			mode    observe.Mode
			domain  string
		}{
			{false, observe.Private, ""}, {false, observe.Ordinary, "child.deny.example"},
			{false, observe.Unverified, "child.deny.example"}, {false, observe.Ordinary, ""},
			{true, observe.Unverified, "child.deny.example"}, {true, observe.Ordinary, "invalid input"},
			{true, observe.Mode(255), ""}, {false, observe.Mode(4), ""}, {true, observe.Private, "private.example"},
		}
		drive(t, s, func(_ *collector.Session, k observe.Sink) {
			for i, v := range cases {
				p := sample(start, i)
				p.App, p.Video, p.Browser, p.Mode, p.Domain = "Chrome", true, v.browser, v.mode, v.domain
				submit(k, p)
			}
			submit(k, sample(start, len(cases)))
		})
		d := day(t, s, start)
		if d.Unified.TotalSeconds != 0 || seconds(d, activity.ReasonUnknown) != int64(len(cases)) {
			t.Fatal("inconsistent sample credited")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			b, err := os.ReadFile(filepath.Join(dir, f.Name()))
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"chrome", ".example", "invalid input"} {
				if bytes.Contains(bytes.ToLower(b), []byte(name)) {
					t.Fatal("identity persisted")
				}
			}
		}
	}
}
