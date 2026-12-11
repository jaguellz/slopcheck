package analyzers

import (
	"go/ast"
	"go/format"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

const (
	shortHelperStatements  = 3
	duplicateMinStatements = 3
)

func privateFunction(fn *ast.FuncDecl) bool {
	return fn.Recv == nil && !fn.Name.IsExported() && fn.Name.Name != "init" && fn.Name.Name != "main" && fn.Name.Name != "_"
}

func forwardingCall(fn *ast.FuncDecl) *ast.CallExpr {
	if len(fn.Body.List) != 1 {
		return nil
	}
	var expr ast.Expr
	switch stmt := fn.Body.List[0].(type) {
	case *ast.ReturnStmt:
		if len(stmt.Results) == 1 {
			expr = stmt.Results[0]
		}
	case *ast.ExprStmt:
		expr = stmt.X
	}
	if expr == nil {
		return nil
	}
	call, _ := ast.Unparen(expr).(*ast.CallExpr)
	return call
}

func isTrivialWrapper(pass *analysis.Pass, fn *ast.FuncDecl) bool {
	if !privateFunction(fn) {
		return false
	}
	call := forwardingCall(fn)
	if call == nil || pass.TypesInfo.Types[call.Fun].IsType() || !safeForwardingCallee(pass, call.Fun) {
		return false
	}
	obj := pass.TypesInfo.Defs[fn.Name].(*types.Func)
	callee := typeutil.Callee(pass.TypesInfo, call)
	if callee == nil || callee == obj {
		return false
	}
	sig := obj.Signature()
	if len(call.Args) != sig.Params().Len() || sig.Variadic() != call.Ellipsis.IsValid() {
		return false
	}
	for i, arg := range call.Args {
		id, ok := ast.Unparen(arg).(*ast.Ident)
		if !ok || pass.TypesInfo.ObjectOf(id) != sig.Params().At(i) {
			return false
		}
	}
	return true
}

func safeForwardingCallee(pass *analysis.Pass, expr ast.Expr) bool {
	expr = ast.Unparen(expr)
	if pass.TypesInfo.Types[expr].IsType() {
		return true
	}
	switch node := expr.(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		return safeForwardingCallee(pass, node.X)
	case *ast.IndexExpr:
		return pass.TypesInfo.Types[node.Index].IsType() && safeForwardingCallee(pass, node.X)
	case *ast.IndexListExpr:
		for _, index := range node.Indices {
			if !pass.TypesInfo.Types[index].IsType() {
				return false
			}
		}
		return safeForwardingCallee(pass, node.X)
	default:
		return false
	}
}

func runTrivialWrapper(pass *analysis.Pass) (any, error) {
	functions(pass, false, func(fn *ast.FuncDecl) {
		if isTrivialWrapper(pass, fn) {
			pass.Reportf(fn.Name.Pos(), "unexported function %s only forwards its parameters", fn.Name.Name)
		}
	})
	return nil, nil
}

func objectUseCounts(pass *analysis.Pass) map[types.Object]int {
	counts := make(map[types.Object]int)
	for _, obj := range pass.TypesInfo.Uses {
		counts[obj]++
	}
	return counts
}

func runSingleUseInterface(pass *analysis.Pass) (any, error) {
	counts := objectUseCounts(pass)
	matchingFiles(pass, false, func(file *ast.File) {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				typ := spec.(*ast.TypeSpec)
				obj := pass.TypesInfo.Defs[typ.Name]
				if typ.Name.IsExported() || typ.Assign.IsValid() || !types.IsInterface(obj.Type()) || counts[obj] != 1 {
					continue
				}
				pass.Reportf(typ.Name.Pos(), "private interface %s has exactly one explicit type use in this package", typ.Name.Name)
			}
		}
	})
	return nil, nil
}

func runOverengineeredHelper(pass *analysis.Pass) (any, error) {
	counts := objectUseCounts(pass)
	callCounts := make(map[*types.Func]int)
	for _, file := range pass.Files {
		inspectCalls(file, func(call *ast.CallExpr) {
			if fn := callFunction(pass, call); fn != nil {
				callCounts[fn]++
			}
		})
	}
	functions(pass, false, func(fn *ast.FuncDecl) {
		if !privateFunction(fn) || len(fn.Body.List) == 0 || len(fn.Body.List) > shortHelperStatements || isTrivialWrapper(pass, fn) {
			return
		}
		obj := pass.TypesInfo.Defs[fn.Name].(*types.Func)
		if counts[obj] != 1 || callCounts[obj] != 1 {
			return
		}
		recursive := false
		inspectCalls(fn.Body, func(call *ast.CallExpr) {
			if callFunction(pass, call) == obj {
				recursive = true
			}
		})
		if !recursive {
			pass.Reportf(fn.Name.Pos(), "short helper %s has a single explicit call site; consider keeping the logic at its caller", fn.Name.Name)
		}
	})
	return nil, nil
}

func duplicates(pass *analysis.Pass, visit func(func(*ast.FuncDecl))) (any, error) {
	seen := make(map[string]*ast.FuncDecl)
	visit(func(fn *ast.FuncDecl) {
		if len(fn.Body.List) < duplicateMinStatements {
			return
		}
		var body strings.Builder
		if err := format.Node(&body, token.NewFileSet(), fn.Body); err != nil {
			return
		}
		key := body.String()
		if previous := seen[key]; previous != nil {
			pass.Reportf(fn.Name.Pos(), "nontrivial body of %s duplicates %s", fn.Name.Name, previous.Name.Name)
			return
		}
		seen[key] = fn
	})
	return nil, nil
}

func runStructuralDuplicate(pass *analysis.Pass) (any, error) {
	return duplicates(pass, func(visit func(*ast.FuncDecl)) { functions(pass, false, visit) })
}

func runTestDuplicate(pass *analysis.Pass) (any, error) {
	return duplicates(pass, func(visit func(*ast.FuncDecl)) { testFunctions(pass, visit) })
}

func runRedundantCheck(pass *analysis.Pass) (any, error) {
	matchingFiles(pass, false, func(file *ast.File) {
		ast.Inspect(file, func(n ast.Node) bool {
			outer, ok := n.(*ast.IfStmt)
			if !ok || len(outer.Body.List) == 0 {
				return true
			}
			inner, ok := outer.Body.List[0].(*ast.IfStmt)
			if ok && inner.Init == nil && sameCondition(pass, outer.Cond, inner.Cond) {
				pass.Reportf(inner.Cond.Pos(), "condition repeats the immediately enclosing if condition")
			}
			return true
		})
	})
	return nil, nil
}

func sameCondition(pass *analysis.Pass, left, right ast.Expr) bool {
	x, y := ast.Unparen(left), ast.Unparen(right)
	if id, ok := x.(*ast.Ident); ok {
		basic, ok := pass.TypesInfo.TypeOf(id).Underlying().(*types.Basic)
		return ok && basic.Info()&types.IsBoolean != 0 && simpleEqual(pass, x, y)
	}
	if negated, ok := x.(*ast.UnaryExpr); ok && negated.Op == token.NOT {
		other, ok := y.(*ast.UnaryExpr)
		_, ident := ast.Unparen(negated.X).(*ast.Ident)
		return ok && ident && other.Op == token.NOT && simpleEqual(pass, negated.X, other.X)
	}
	first, ok := x.(*ast.BinaryExpr)
	if !ok || (first.Op != token.EQL && first.Op != token.NEQ) {
		return false
	}
	second, ok := y.(*ast.BinaryExpr)
	if !ok || second.Op != first.Op {
		return false
	}
	firstID, secondID := nilComparedIdentifier(pass, first), nilComparedIdentifier(pass, second)
	return firstID != nil && secondID != nil && simpleEqual(pass, firstID, secondID)
}

func nilComparedIdentifier(pass *analysis.Pass, expr *ast.BinaryExpr) *ast.Ident {
	left, lok := ast.Unparen(expr.X).(*ast.Ident)
	right, rok := ast.Unparen(expr.Y).(*ast.Ident)
	if !lok || !rok {
		return nil
	}
	if pass.TypesInfo.ObjectOf(left) == types.Universe.Lookup("nil") {
		return right
	}
	if pass.TypesInfo.ObjectOf(right) == types.Universe.Lookup("nil") {
		return left
	}
	return nil
}
