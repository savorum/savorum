package architecture_test

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
	"testing"

	gopackages "golang.org/x/tools/go/packages"
)

// Application services and handlers receive their capabilities at construction.
func TestApplicationCapabilitiesAreStaticallyWired(t *testing.T) {
	t.Parallel()

	config := &gopackages.Config{Dir: moduleRoot(t), Mode: gopackages.LoadSyntax, BuildFlags: []string{"-tags=nodynamic"}}

	var patterns []string

	for name, layer := range packages {
		if layer == model || layer == service || layer == transport || layer == composition {
			patterns = append(patterns, "./internal/"+name)
		}
	}

	slices.Sort(patterns)

	loaded, err := gopackages.Load(config, patterns...)
	if err != nil {
		t.Fatal(err)
	}

	if len(loaded) == 0 || gopackages.PrintErrors(loaded) != 0 {
		t.Fatal("could not type-check application packages")
	}

	for _, pkg := range loaded {
		checkPackageCapabilities(t, pkg)
	}
}

func checkPackageCapabilities(t *testing.T, pkg *gopackages.Package) {
	t.Helper()

	checkCapability := func(operand ast.Expr, target ast.Expr) {
		sourceType := pkg.TypesInfo.TypeOf(operand)

		targetType := pkg.TypesInfo.TypeOf(target)
		if targetType != nil && applicationCapability(sourceType, targetType) {
			t.Errorf("%s: require %s at construction instead of asserting it on %s", pkg.Fset.Position(target.Pos()), targetType, sourceType)
		}
	}

	for _, file := range pkg.Syntax {
		for node := range ast.Preorder(file) {
			switch n := node.(type) {
			case *ast.TypeAssertExpr:
				if n.Type != nil {
					checkCapability(n.X, n.Type)
				}
			case *ast.TypeSwitchStmt:
				operand := switchOperand(n)
				for _, item := range n.Body.List {
					clause, ok := item.(*ast.CaseClause)
					if !ok {
						t.Fatalf("unexpected type switch clause %T", item)
					}

					for _, typ := range clause.List {
						checkCapability(operand, typ)
					}
				}
			}
		}
	}
}

func switchOperand(stmt *ast.TypeSwitchStmt) ast.Expr {
	for node := range ast.Preorder(stmt.Assign) {
		if assertion, ok := node.(*ast.TypeAssertExpr); ok && assertion.Type == nil {
			return assertion.X
		}
	}

	panic("type switch without guard")
}

func applicationCapability(source, target types.Type) bool {
	if iface, ok := target.Underlying().(*types.Interface); ok && iface.NumMethods() > 0 {
		// Anonymous side interfaces have no owner. A named external interface
		// belongs to the dependency that defines it.
		if _, named := types.Unalias(target).(*types.Named); !named {
			return true
		}

		return applicationType(target)
	}

	return applicationType(source) && applicationType(target) && types.NewMethodSet(target).Len() > 0
}

func applicationType(typ types.Type) bool {
	typ = types.Unalias(typ)
	if ptr, ok := typ.(*types.Pointer); ok {
		typ = types.Unalias(ptr.Elem())
	}

	named, ok := typ.(*types.Named)

	return ok && named.Obj().Pkg() != nil && strings.HasPrefix(named.Obj().Pkg().Path(), module+"internal/")
}
