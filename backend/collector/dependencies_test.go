package collector_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Inspect imports in every production source file, including GOOS-specific
// files excluded from the current build. Keep the assembly root separate
// from both providers and the storage adapter.
func TestModuleBoundaries(t *testing.T) {
	const module = "ohmytai/backend/"
	allowed := map[string][]string{
		".":                  {"activity", "observe", "internal/native", "internal/com", "internal/desktop", "internal/media", "internal/playback", "internal/site", "internal/probe", "internal/recording", "internal/timeline"},
		"observe":            {},
		"internal/native":    {"observe"},
		"internal/desktop":   {"observe", "internal/native"},
		"internal/com":       {},
		"internal/site":      {"observe", "internal/native", "internal/com"},
		"internal/media":     {"internal/native", "internal/com"},
		"internal/probe":     {"observe", "internal/native"},
		"internal/playback":  {},
		"internal/timeline":  {"observe"},
		"internal/recording": {"activity", "observe", "internal/timeline"},
		// A source for tests and the development bridge; no package of the
		// collector may import it.
		"simulate": {"activity", "collector", "observe", "internal/native", "internal/probe"},
	}
	for _, root := range []string{".", "../activity"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			pkg := filepath.ToSlash(filepath.Dir(path))
			for _, i := range f.Imports {
				name, err := strconv.Unquote(i.Path.Value)
				if err != nil {
					return err
				}
				if root != "." {
					if strings.HasPrefix(name, module+"collector") {
						t.Errorf("reverse dependency in %s", path)
					}
					continue
				}
				if strings.HasPrefix(name, module) {
					dep := strings.TrimPrefix(strings.TrimPrefix(name, module), "collector/")
					if !slices.Contains(allowed[pkg], dep) {
						t.Errorf("%s imports %s", path, name)
					}
				} else if name == "golang.org/x/sys/windows" || name == "syscall" || name == "unsafe" {
					if !strings.HasSuffix(path, "_windows_amd64.go") {
						t.Errorf("platform leak in %s", path)
					}
				} else if strings.Contains(name, ".") || name == "database/sql" || name == "C" || strings.HasPrefix(name, "net/") {
					t.Errorf("unexpected dependency %s in %s", name, path)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
