package dataops

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ohmytai/desktop/internal/websites"
)

func TestSitesLeftOutAfterARestore(t *testing.T) {
	doc := func(on bool, omit ...string) string {
		d := websites.New()
		d.Enabled, d.Omit = on, append(d.Omit, omit...)
		b, err := d.Encode()
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for name, c := range map[string]struct {
		restored, live string // "" for no file
		want           string // "" for nothing to change
	}{
		"a backup that leaves nothing out":  {"", doc(true, "a.example"), ""},
		"nothing here yet":                  {doc(false, "a.example"), "", doc(false, "a.example")},
		"both, and the switch stays":        {doc(false, "a.example", "b.example"), doc(true, "c.example", "a.example"), doc(true, "c.example", "a.example", "b.example")},
		"a damaged file is replaced":        {doc(false, "a.example"), "{", doc(false, "a.example")},
		"a file of a later version remains": {doc(false, "a.example"), `{"version":2}`, ""},
	} {
		dir := t.TempDir()
		restored, live, staged := filepath.Join(dir, "restored"), filepath.Join(dir, websites.FileName), filepath.Join(dir, "staged")
		for path, body := range map[string]string{restored: c.restored, live: c.live} {
			if body != "" {
				if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		change, ok, err := stageLeftOut(restored, live, staged)
		if err != nil || ok != (c.want != "") {
			t.Fatal(name, ok, err)
		}
		got, err := os.ReadFile(staged)
		if c.want == "" {
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatal(name, err)
			}
			continue
		}
		a, err1 := websites.Parse(got)
		b, err2 := websites.Parse([]byte(c.want))
		if err1 != nil || err2 != nil || a.Enabled != b.Enabled || !slices.Equal(a.Omit, b.Omit) || change.Name != websites.FileName || change.Remove {
			t.Fatal(name, string(got), change)
		}
	}
}
