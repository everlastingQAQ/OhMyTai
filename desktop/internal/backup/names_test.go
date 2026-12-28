package backup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"ohmytai/desktop/internal/appnames"
)

// names.json travels in the manifest, which is then of version 2: a build from
// before it says that the backup is newer. Without merged names the backup is
// one that such a build restores.
func TestNamesTravelInTheManifest(t *testing.T) {
	src := profile(t, 10)
	path, m := written(t, src)
	if m.Version != Version || m.Names != nil {
		t.Fatal(m)
	}
	dir := t.TempDir()
	if _, err := Extract(t.Context(), path, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, Names)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("names out of nowhere", err)
	}

	d, err := appnames.New().Categorize([]string{"旧名称"}, "Study").Join("Editor", []string{"old editor", "edit 2"}, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := d.Encode()
	if err != nil {
		t.Fatal(err)
	}
	put(t, src.Names, b)
	path, m = written(t, src)
	if m.Version != versioned || m.Names == nil || len(m.Files) != 4 {
		t.Fatal(m)
	}
	dir = t.TempDir()
	if _, err := Extract(t.Context(), path, dir); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(get(t, filepath.Join(dir, Names)), b) {
		t.Fatal(string(get(t, filepath.Join(dir, Names))))
	}

	for name, c := range map[string]struct {
		edit func(map[string]any)
		want error
	}{
		"names in the first version": {func(m map[string]any) { m["version"] = 1 }, ErrDamaged},
		"version 2 without names":    {func(m map[string]any) { delete(m, "names") }, ErrDamaged},
		"names that make no sense": {func(m map[string]any) {
			m["names"] = map[string]any{"version": 1, "names": map[string]any{"a": "none"}, "merges": []any{}}
		}, ErrDamaged},
		"newer names": {func(m map[string]any) {
			m["names"] = map[string]any{"version": 2, "names": map[string]any{}, "merges": []any{}}
		}, ErrDamaged},
	} {
		refused(t, name, rebuild(t, path, manifestOf(t, c.edit)), c.want)
	}

	// One this program cannot read is left out, and stays where it is.
	for _, bad := range []string{`{`, `{"version":7}`, ""} {
		put(t, src.Names, []byte(bad))
		if _, m := written(t, src); m.Version != Version || m.Names != nil {
			t.Fatal(bad, m)
		}
		if string(get(t, src.Names)) != bad {
			t.Fatal("changed", bad)
		}
	}
}
