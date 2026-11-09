// Package archtest holds checks on the shape of the code itself.
package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// Collections of the database are reached only through repository packages, so every query is in a place a reviewer looks at, and the
// tenant rules cannot be bypassed from a handler or a service. Files that may touch the driver's collections: repository (the queries),
// database (connection and indexes), testdb (test fixtures), cmd/loadseed (a stand-alone load-test data generator that refuses any database
// not named loadtest and is never part of the API). Tests are free to inspect the database.
func TestDatabaseCollectionsAreOnlyUsedInRepositories(t *testing.T) {
	allowed := func(path string) bool {
		p := filepath.ToSlash(path)
		for _, ok := range []string{"internal/repository/", "internal/database/", "internal/testdb/", "cmd/loadseed/"} {
			if strings.Contains(p, ok) {
				return true
			}
		}
		return false
	}
	fset := token.NewFileSet()
	checked := 0
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || allowed(path) {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		checked++
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				switch x.Sel.Name {
				case "Collection", "GridFSBucket":
					t.Errorf("%s: %s.%s reaches a database collection outside a repository package", fset.Position(x.Pos()), exprName(x.X), x.Sel.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 50 {
		t.Fatalf("only %d files were checked: the walk is not reaching the code", checked)
	}
}

func exprName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return exprName(x.X) + "." + x.Sel.Name
	}
	return "…"
}
