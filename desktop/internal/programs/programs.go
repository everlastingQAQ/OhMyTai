// Package programs knows which category a common Windows program usually
// belongs in, by the name of its executable. It is a table and nothing more:
// it reads no file, knows no settings and decides nothing about them.
package programs

import (
	_ "embed"
	"iter"
	"maps"
	"strings"
)

// The names and what supports each of them: programs.tsv.
//
//go:embed programs.tsv
var table string

type entry struct{ category, exe, source string }

var byExe = func() map[string]string {
	out := map[string]string{}
	for _, e := range parse(table) {
		out[e.exe] = e.category
	}
	return out
}()

// parse reads the lines of the table. Its form is held by the test.
func parse(text string) []entry {
	var out []entry
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		category, rest, _ := strings.Cut(line, "\t")
		exe, source, _ := strings.Cut(rest, "\t")
		out = append(out, entry{category, exe, source})
	}
	return out
}

// Category is the usual category of the program in exe, a file name without a
// path: one of the five every installation begins with.
func Category(exe string) (string, bool) {
	c, ok := byExe[strings.ToLower(strings.TrimSpace(exe))]
	return c, ok
}

// All is every program of the table, its executable in lower case, with its
// category.
func All() iter.Seq2[string, string] { return maps.All(byExe) }
