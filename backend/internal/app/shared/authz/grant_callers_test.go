package authz_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// grantCallers are the only packages that may call GrantSystem, by their
// directory under the module: app/order's System runs a staff write path
// for the worker (ADR 0039, decided during the build). A new caller widens
// what a system principal may do and needs its own review and ADR line.
var grantCallers = []string{"internal/app/order"}

// TestGrantSystem_OnlyAppOrderCallsIt reads every non-test Go file of the
// module and fails on a call of authz.GrantSystem outside grantCallers
// (security review of step 10.6, L1).
func TestGrantSystem_OnlyAppOrderCallsIt(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("../../../..") // the module, from internal/app/shared/authz
	if err != nil {
		t.Fatal(err)
	}
	var callers []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if callsGrant(t, path) {
			rel, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return err
			}
			callers = append(callers, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range callers {
		if !slices.Contains(grantCallers, c) {
			t.Errorf("%s calls authz.GrantSystem; only %v may", c, grantCallers)
		}
	}
	if !slices.Contains(callers, "internal/app/order") {
		t.Errorf("the scan found no call in app/order (found %v): it no longer sees the code", callers)
	}
}

// callsGrant reports whether the file at path calls authz.GrantSystem.
func callsGrant(t *testing.T, path string) bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "GrantSystem" {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "authz" {
				found = true
			}
		}
		return !found
	})
	return found
}
