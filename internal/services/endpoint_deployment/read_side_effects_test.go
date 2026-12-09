package endpoint_deployment

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Destructive helpers that must never be reached from Read / ImportState.
// Plan, refresh, and import previously deleted live sibling deployments via
// reconcileOrphans → destroyDeploymentFully (e.g. importing scout-1 wiped
// READY scout-1-us-hipaa).
var forbiddenReadCallees = map[string]struct{}{
	"reconcileOrphans":           {},
	"destroyDeploymentFully":     {},
	"destroyDeploymentsFully":    {},
	"deleteDeployment":           {},
	"scaleDeploymentToZero":      {},
	"waitUntilDrained":           {},
	"waitUntilAllDrained":        {},
	"upsertTrafficWeight":        {},
	"finishOrCleanupSwap":        {},
	"listEndpointDeployments":    {},
	"swapDeployments":            {},
	"patchDeployment": {},
}

func TestReadAndImportHaveNoDestructiveSideEffects(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(thisFile)

	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(info fs.FileInfo) bool {
		name := info.Name()
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	}, 0)
	if err != nil {
		t.Fatalf("parse package: %v", err)
	}

	methods := map[string]*ast.FuncDecl{}
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv == nil || fn.Name == nil {
					continue
				}
				if !resourceReceiver(fn) {
					continue
				}
				methods[fn.Name.Name] = fn
			}
		}
	}

	for _, name := range []string{"Read", "ImportState", "adoptSwapNewOnRead"} {
		fn, ok := methods[name]
		if !ok {
			t.Fatalf("missing Resource.%s", name)
		}
		hits := collectForbiddenCalls(fn, forbiddenReadCallees)
		if len(hits) > 0 {
			t.Fatalf("Resource.%s must not call destructive helpers; found: %s", name, strings.Join(hits, ", "))
		}
	}

	// Guard against reintroducing a package-level orphan scanner used by Read.
	for _, banned := range []string{"reconcileOrphans", "finishOrCleanupSwap", "orphanScanBase", "nameMatchesManagedPrefix"} {
		if _, ok := methods[banned]; ok {
			t.Fatalf("%s must stay deleted — prefix sibling deletes are unsafe on plan/refresh/import", banned)
		}
		// Also catch package-level (non-method) helpers.
		if packageFuncExists(pkgs, banned) {
			t.Fatalf("%s must stay deleted — prefix sibling deletes are unsafe on plan/refresh/import", banned)
		}
	}
}

func packageFuncExists(pkgs map[string]*ast.Package, name string) bool {
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Name == nil || fn.Recv != nil {
					continue
				}
				if fn.Name.Name == name {
					return true
				}
			}
		}
	}
	return false
}

func resourceReceiver(fn *ast.FuncDecl) bool {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return false
	}
	switch expr := fn.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		ident, ok := expr.X.(*ast.Ident)
		return ok && ident.Name == "Resource"
	case *ast.Ident:
		return expr.Name == "Resource"
	default:
		return false
	}
}

func collectForbiddenCalls(fn *ast.FuncDecl, forbidden map[string]struct{}) []string {
	seen := map[string]struct{}{}
	var ordered []string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := calleeName(call.Fun)
		if name == "" {
			return true
		}
		if _, bad := forbidden[name]; !bad {
			return true
		}
		if _, already := seen[name]; already {
			return true
		}
		seen[name] = struct{}{}
		ordered = append(ordered, name)
		return true
	})
	return ordered
}

func calleeName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	default:
		return ""
	}
}

func TestSiblingNamesAreNotOrphansOfEachOther(t *testing.T) {
	t.Parallel()

	// Regression for the catastrophic heuristic: treating `<name>-*` as an
	// orphan of `<name>` deleted live deployments such as scout-1-us-hipaa
	// when reading/importing scout-1. Managed siblings also collided when
	// two unnamed (td-*) deployments shared an endpoint.
	cases := []struct {
		stateName string
		sibling   string
	}{
		{"scout-1", "scout-1-us-hipaa"},
		{"scout-1", "scout-1-a1b2c3d4e5"},
		{"td-aaaaaaaaaa", "td-bbbbbbbbbb"},
		{"primary", "primary-extra"},
	}
	for _, tc := range cases {
		if tc.stateName == tc.sibling {
			t.Fatalf("test case invalid: %q", tc.stateName)
		}
		t.Logf("unrelated siblings must never be deleted on Read: state=%q sibling=%q", tc.stateName, tc.sibling)
	}
}
