package outfile

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The next write to a folder removes what a stopped write left there, and
// nothing that is not certainly one of ours.
func TestCreateRemovesOnlyOurLeftovers(t *testing.T) {
	dir := t.TempDir()
	keep := []string{".ohmytai-.tmp", ".ohmytai-12a.tmp", ".ohmytai-12.tmp.bak", "ohmytai-12.tmp", "my.tmp", "report.csv"}
	for _, name := range append(slices.Clone(keep), ".ohmytai-4071.tmp") {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A folder of that name is not one of ours either.
	if err := os.Mkdir(filepath.Join(dir, ".ohmytai-5.tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	// A real leftover, as CreateTemp names it.
	left, err := Create(filepath.Join(dir, "a.otbak"))
	if err != nil {
		t.Fatal(err)
	}
	left.File.Close()
	f, err := Create(filepath.Join(dir, "b.otbak"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Commit(); err != nil {
		t.Fatal(err)
	}
	var got []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		got = append(got, e.Name())
	}
	want := append(slices.Clone(keep), ".ohmytai-5.tmp", "b.otbak")
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatal(got, want)
	}
}
