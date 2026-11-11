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

// A list read from a growing collection must say how it is bounded: a method that calls Find must also set a limit (SetLimit, or the
// repository's Page.find / Page.orDefault) or carry a `// unbounded: <reason>` comment that a reviewer can weigh. This stops a new
// whole-collection read from slipping in (SCALING_PLAN.md 1.1).
func TestRepositoryFindsAreBoundedOrExplained(t *testing.T) {
	fset := token.NewFileSet()
	checked, finds := 0, 0
	err := filepath.WalkDir("../repository", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		checked++
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			calls, bounded := 0, false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					switch sel.Sel.Name {
					case "SetLimit", "find", "orDefault":
						bounded = true
					}
				}
				if call, ok := n.(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Find" {
						calls++
					}
				}
				return true
			})
			if calls == 0 {
				continue
			}
			finds += calls
			for _, cg := range f.Comments {
				if cg.Pos() >= fn.Body.Pos() && cg.End() <= fn.Body.End() && strings.Contains(cg.Text(), "unbounded:") {
					bounded = true
				}
			}
			if !bounded {
				t.Errorf("%s: %s calls Find with no limit; set one (SetLimit, Page) or explain with a `// unbounded: <reason>` comment", fset.Position(fn.Pos()), fn.Name.Name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 20 || finds < 30 {
		t.Fatalf("checked %d files and %d Find calls: the walk is not reaching the repositories", checked, finds)
	}
}
