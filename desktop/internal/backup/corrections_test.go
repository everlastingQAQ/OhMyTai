package backup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ohmytai/backend/activity/correction"
	"ohmytai/desktop/internal/correctionfile"
)

func TestCorrectionsTravelInTheManifest(t *testing.T) {
	src := profile(t, 10)
	src.Corrections = filepath.Join(filepath.Dir(src.Database), Corrections)
	// Without any, the backup is one an older build restores.
	path, m := written(t, src)
	if m.Version != Version || m.Corrections != nil {
		t.Fatal(m)
	}
	dir := t.TempDir()
	if _, err := Extract(t.Context(), path, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, Corrections)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("corrections out of nowhere", err)
	}

	l := correction.List{{ID: 2, Start: 100, End: 200, App: "旧编辑器", Category: "work", Made: 300}, {ID: 5, Start: 150, End: 160, Made: 301}}
	b, err := correctionfile.Encode(l)
	if err != nil {
		t.Fatal(err)
	}
	put(t, src.Corrections, b)
	path, m = written(t, src)
	// No entry of their own: an older build would call that foreign.
	if m.Version != corrected || !slices.Equal(m.Corrections, l) || len(m.Files) != 4 {
		t.Fatal(m)
	}
	dir = t.TempDir()
	if _, err := Extract(t.Context(), path, dir); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(get(t, filepath.Join(dir, Corrections)), b) {
		t.Fatal(string(get(t, filepath.Join(dir, Corrections))))
	}

	for name, c := range map[string]struct {
		edit func(map[string]any)
		want error
	}{
		"in the first version": {func(m map[string]any) { m["version"] = 1 }, ErrDamaged},
		"version 4 without":    {func(m map[string]any) { delete(m, "corrections") }, ErrDamaged},
		"version 4 with none":  {func(m map[string]any) { m["corrections"] = []any{} }, ErrDamaged},
		"one that cannot be": {func(m map[string]any) {
			m["corrections"] = []any{map[string]any{"id": 1, "start": 200, "end": 100, "made": 300}}
		}, ErrDamaged},
		"a newer field": {func(m map[string]any) {
			m["corrections"] = []any{map[string]any{"id": 1, "start": 100, "end": 200, "made": 300, "note": "x"}}
		}, ErrDamaged},
	} {
		refused(t, name, rebuild(t, path, manifestOf(t, c.edit)), c.want)
	}

	// An automatic backup is taken again once the corrections have changed.
	auto := t.TempDir()
	first, err := Safety(t.Context(), src, auto, when)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Safety(t.Context(), src, auto, when); err != nil || again != first {
		t.Fatal(again, err)
	}
	next, err := correctionfile.Encode(l[:1])
	if err != nil {
		t.Fatal(err)
	}
	put(t, src.Corrections, next)
	if third, err := Safety(t.Context(), src, auto, when); err != nil || third == first {
		t.Fatal(third, err)
	}

	// One this program cannot read is left out, and stays where it is.
	for _, bad := range []string{`{`, `{"version":7}`, ""} {
		put(t, src.Corrections, []byte(bad))
		if _, m := written(t, src); m.Version != Version || m.Corrections != nil {
			t.Fatal(bad, m)
		}
		if string(get(t, src.Corrections)) != bad {
			t.Fatal("changed", bad)
		}
	}
}
