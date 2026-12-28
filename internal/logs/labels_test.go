package logs

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The panel names every field that Mio logs, and none that is gone.
func TestPanelNamesEveryField(t *testing.T) {
	src, err := os.ReadFile("../../web/src/lib/logs.ts")
	if err != nil {
		t.Fatal(err)
	}
	table := regexp.MustCompile(`(?s)const LABELS[^{]*\{(.*?)\n\}`).FindSubmatch(src)
	if table == nil {
		t.Fatal("logs.ts has no table of labels")
	}
	named := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^  (\w+): `).FindAllSubmatch(table[1], -1) {
		named[string(m[1])] = true
	}

	logged := map[string]string{}
	for _, dir := range []string{"..", "../../cmd"} {
		if err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				err = loggedIn(path, logged)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	for key, at := range logged {
		if !named[key] {
			t.Errorf("logs.ts has no label for %q, logged at %s", key, at)
		}
	}
	for key := range named {
		if logged[key] == "" {
			t.Errorf("logs.ts has a label for %q, which nothing logs", key)
		}
	}
}

// before is how many arguments come before the fields of each call that takes some.
var before = map[string]int{"Debug": 1, "Info": 1, "Warn": 1, "Error": 1, "Log": 3, "append": 1}

// word is what a key looks like, which other texts in a list do not.
var word = regexp.MustCompile(`^\w+$`)

// called is the name of what a call calls, unless it only answers a request.
func called(fun ast.Expr) string {
	switch fun := fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		if of, ok := fun.X.(*ast.Ident); !ok || of.Name != "http" {
			return fun.Sel.Name
		}
	}
	return ""
}

// loggedIn adds the keys that a file logs, with where it does. They are written
// out in the calls of loggers, and in what such a file appends to a list of
// attributes or starts one with.
func loggedIn(path string, keys map[string]string) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(file.Imports, func(i *ast.ImportSpec) bool { return i.Path.Value == `"log/slog"` }) {
		return nil
	}
	pairs := func(args []ast.Expr) {
		for pair := range slices.Chunk(args, 2) {
			key, ok := pair[0].(*ast.BasicLit)
			if !ok || key.Kind != token.STRING || len(pair) < 2 {
				return
			}
			name, _ := strconv.Unquote(key.Value)
			if !word.MatchString(name) {
				return
			}
			keys[name] = fset.Position(key.Pos()).String()
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if at, ok := before[called(n.Fun)]; ok && len(n.Args) > at {
				pairs(n.Args[at:])
			}
		case *ast.CompositeLit:
			if list, ok := n.Type.(*ast.ArrayType); ok {
				if of, ok := list.Elt.(*ast.Ident); ok && of.Name == "any" {
					pairs(n.Elts)
				}
			}
		}
		return true
	})
	return nil
}
