package backup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ohmytai/desktop/internal/websites"
)

// Only the sites left out travel, in the manifest, which is then of version 3.
func TestSitesLeftOutTravelInTheManifest(t *testing.T) {
	src := profile(t, 10)
	src.Sites = filepath.Join(filepath.Dir(src.Database), Sites)
	on := websites.New()
	on.Enabled = true
	if err := websites.Save(src.Sites, on); err != nil {
		t.Fatal(err)
	}
	// The switch alone is nothing to carry: an older build can restore this.
	path, m := written(t, src)
	if m.Version != Version || m.LeftOut != nil {
		t.Fatal(m)
	}
	on.Omit = []string{"bank.example", "mail.example"}
	if err := websites.Save(src.Sites, on); err != nil {
		t.Fatal(err)
	}
	path, m = written(t, src)
	if m.Version != leavesOut || !slices.Equal(m.LeftOut, on.Omit) {
		t.Fatal(m)
	}
	dir := t.TempDir()
	if _, err := Extract(t.Context(), path, dir); err != nil {
		t.Fatal(err)
	}
	got, err := websites.Parse(get(t, filepath.Join(dir, Sites)))
	if err != nil || got.Enabled || !slices.Equal(got.Omit, on.Omit) {
		t.Fatal(got, err)
	}

	for name, edit := range map[string]func(map[string]any){
		"sites in the first version": func(m map[string]any) { m["version"] = 1 },
		"sites in the second":        func(m map[string]any) { m["version"] = 2 },
		"version 3 without sites":    func(m map[string]any) { delete(m, "leftOut") },
		"not a site":                 func(m map[string]any) { m["leftOut"] = []any{"https://bank.example/account"} },
		"a site twice":               func(m map[string]any) { m["leftOut"] = []any{"a.example", "a.example"} },
	} {
		refused(t, name, rebuild(t, path, manifestOf(t, edit)), ErrDamaged)
	}

	// A file this program cannot read is left out, and stays where it is.
	for _, bad := range []string{`{`, `{"version":7}`, ""} {
		put(t, src.Sites, []byte(bad))
		if _, m := written(t, src); m.Version != Version || m.LeftOut != nil {
			t.Fatal(bad, m)
		}
		if string(get(t, src.Sites)) != bad {
			t.Fatal("changed", bad)
		}
	}
	if err := os.Remove(src.Sites); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, m := written(t, src); m.Version != Version {
		t.Fatal(m)
	}
}

// A backup of c1a513c may leave out names of the local network. Its records
// restore; those names are dropped from the list.
func TestBackupOfAnEarlierListWithLocalNames(t *testing.T) {
	src := profile(t, 10)
	src.Sites = filepath.Join(filepath.Dir(src.Database), Sites)
	on := websites.New()
	on.Omit = []string{"bank.example"}
	if err := websites.Save(src.Sites, on); err != nil {
		t.Fatal(err)
	}
	path, _ := written(t, src)
	for _, c := range []struct{ had, kept []any }{
		{[]any{"bank.example", "nas.local", "router.lan"}, []any{"bank.example"}},
		{[]any{"nas.local"}, []any{}},
	} {
		dir := t.TempDir()
		if _, err := Extract(t.Context(), rebuild(t, path, manifestOf(t, func(m map[string]any) { m["leftOut"] = c.had })), dir); err != nil {
			t.Fatal(c.had, err)
		}
		got, err := websites.Parse(get(t, filepath.Join(dir, Sites)))
		if err != nil || len(got.Omit) != len(c.kept) || len(c.kept) > 0 && got.Omit[0] != c.kept[0] {
			t.Fatal(c.had, got, err)
		}
	}
	// And one that this program makes of such a file carries only the rest.
	put(t, src.Sites, []byte(`{"version":1,"enabled":true,"omit":["nas.local","bank.example"]}`))
	if _, m := written(t, src); !slices.Equal(m.LeftOut, []string{"bank.example"}) {
		t.Fatal(m.LeftOut)
	}
}
