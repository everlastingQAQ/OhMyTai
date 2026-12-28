package internal_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// The Chinese that is kept or compared rather than said, and so has no other
// language: a whole file, or single words of one.
var kept = map[string][]string{
	"internal/csvexport/csv.go":       {"=+-@\t\r\n＝＋－＠"}, // what starts a formula
	"internal/settings/categories.go": {"工作", "学习", "沟通", "娱乐", "其他", "未分类", "全部", "不记录"},
}

var verbs = regexp.MustCompile(`%[-+ #0]*[0-9]*(\.[0-9]+)?[a-zA-Z%]`)

// chinese reports a Chinese character or a punctuation mark only Chinese uses.
func chinese(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.Is(unicode.Han, r) || r >= 0x3000 && r <= 0x303f || r >= 0xff00 && r <= 0xffef
	})
}

func literal(e ast.Expr) (string, bool) {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(l.Value)
	return s, err == nil
}

// Every text the program says is a lang.T: that it has both languages the
// compiler sees to, that neither is empty and both take the same values is
// checked here, and so is that nothing Chinese is said without it.
func TestEveryTextHasBothLanguages(t *testing.T) {
	texts := 0
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(strings.TrimPrefix(path, ".."+string(filepath.Separator)))
		words, whole := kept[name]
		first := map[ast.Expr]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				s, ok := x.Fun.(*ast.SelectorExpr)
				if !ok || s.Sel.Name != "T" {
					return true
				}
				if pkg, ok := s.X.(*ast.Ident); !ok || pkg.Name != "lang" {
					return true
				}
				at := fset.Position(x.Pos())
				zh, a := literal(x.Args[0])
				en, b := literal(x.Args[1])
				switch {
				case !a || !b:
					t.Errorf("%s: a text is written out in both languages", at)
				case zh == "" || en == "":
					t.Errorf("%s: %q %q: a language is missing", at, zh, en)
				case chinese(en):
					t.Errorf("%s: the English has Chinese in it: %q", at, en)
				case !slices.Equal(verbs.FindAllString(zh, -1), verbs.FindAllString(en, -1)):
					t.Errorf("%s: %q and %q take different values", at, zh, en)
				}
				texts++
				first[x.Args[0]] = true
			case *ast.BasicLit:
				if s, ok := literal(x); ok && chinese(s) && !first[x] && !(whole && (words == nil || slices.Contains(words, s))) {
					t.Errorf("%s: %q is Chinese only", fset.Position(x.Pos()), s)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if texts < 100 {
		t.Error("only", texts, "texts found")
	}
}
