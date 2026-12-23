package sqlitestore

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// A successful sqlite3_close_v2 alone cannot prove that there are no
// surviving statements or ancillary handles. Review the close protocol
// before adding any of these facilities, including on another GOOS.
func TestNoLongLivedSQLiteObjects(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("missing storage sources", err)
	}
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for node := range ast.Preorder(f) {
			switch n := node.(type) {
			case *ast.SelectorExpr:
				switch strings.ToLower(n.Sel.Name) {
				case "prepare", "preparecontext", "newbackup", "newrestore", "openblob", "registermodule", "registervirtualtable":
					t.Error(fset.Position(n.Pos()), "review SQLite handle lifetime")
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && strings.Contains(strings.ToUpper(strings.Join(strings.Fields(n.Value), " ")), "VIRTUAL TABLE") {
					t.Error(fset.Position(n.Pos()), "review virtual table lifetime")
				}
			}
		}
	}
}
