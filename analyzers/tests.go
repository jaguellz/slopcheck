package analyzers

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
)

const defaultTestNestingLimit = 2

func runTestManualParallelism(pass *analysis.Pass) (any, error) {
	testFunctions(pass, func(fn *ast.FuncDecl) {
		inspectTestLoops(pass, fn.Body)
	})
	return nil, nil
}

func inspectTestLoops(pass *analysis.Pass, body *ast.BlockStmt) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ForStmt:
			reportManualTestGoroutines(pass, n.Body)
		case *ast.RangeStmt:
			reportManualTestGoroutines(pass, n.Body)
		case *ast.CallExpr:
			if functionName(callFunction(pass, n)) == testingTName+".Run" {
				if subtest, ok := ast.Unparen(n.Args[len(n.Args)-1]).(*ast.FuncLit); ok {
					inspectTestLoops(pass, subtest.Body)
				}
			}
		}
		return true
	})
}

func reportManualTestGoroutines(pass *analysis.Pass, body *ast.BlockStmt) {
	for _, stmt := range body.List {
		launch, ok := stmt.(*ast.GoStmt)
		if !ok {
			continue
		}
		if literal, ok := ast.Unparen(launch.Call.Fun).(*ast.FuncLit); ok && isManualTestGoroutine(pass, literal.Body) {
			pass.Reportf(launch.Pos(), "manual test parallelism: loop launches a goroutine that calls testing.T and sync.WaitGroup.Done")
		}
	}
}

func isManualTestGoroutine(pass *analysis.Pass, body *ast.BlockStmt) bool {
	var testingMethod, done bool
	inspectDirectCalls(body, func(call *ast.CallExpr) {
		if functionName(callFunction(pass, call)) == "sync.WaitGroup.Done" {
			done = true
		}
		if selector, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
			selection := pass.TypesInfo.Selections[selector]
			if selection != nil && selection.Kind() != types.FieldVal && receiverTypeName(selection.Recv()) == testingTName {
				testingMethod = true
			}
		}
	})
	return testingMethod && done
}

func assertSelfAnalyzer() *analysis.Analyzer {
	var config string
	a := analyzer("testassertself", "report configured assertion calls comparing an expression with itself", func(pass *analysis.Pass) (any, error) {
		symbols := symbolSet(config)
		if len(symbols) == 0 {
			return nil, nil
		}
		matchingFiles(pass, true, func(file *ast.File) {
			inspectCalls(file, func(call *ast.CallExpr) {
				if len(call.Args) >= 3 && matchingCall(pass, symbols, call) && simpleEqual(pass, call.Args[1], call.Args[2]) {
					pass.Reportf(call.Pos(), "configured assertion compares the same identifier or literal with itself")
				}
			})
		})
		return nil, nil
	})
	a.Flags.StringVar(&config, "symbols", "", "comma-separated assertion names accepting (t, expected, actual, ...)")
	return a
}

func runFixtureError(pass *analysis.Pass) (any, error) {
	matchingFiles(pass, true, func(file *ast.File) {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				reportDiscardedErrors(pass, n.Lhs, n.Rhs)
			case *ast.ValueSpec:
				lhs := make([]ast.Expr, len(n.Names))
				for i, name := range n.Names {
					lhs[i] = name
				}
				reportDiscardedErrors(pass, lhs, n.Values)
			}
			return true
		})
	})
	return nil, nil
}

func reportDiscardedErrors(pass *analysis.Pass, lhs, rhs []ast.Expr) {
	if len(rhs) == 1 {
		call, ok := ast.Unparen(rhs[0]).(*ast.CallExpr)
		if ok {
			if tuple, ok := pass.TypesInfo.TypeOf(call).(*types.Tuple); ok && tuple.Len() == len(lhs) {
				for i, ident := range lhs {
					reportDiscard(pass, ident, tuple.At(i).Type())
				}
				return
			}
		}
	}
	if len(lhs) != len(rhs) {
		return
	}
	for i, expr := range rhs {
		if call, ok := ast.Unparen(expr).(*ast.CallExpr); ok && !pass.TypesInfo.Types[call.Fun].IsType() {
			reportDiscard(pass, lhs[i], pass.TypesInfo.TypeOf(call))
		}
	}
}

func reportDiscard(pass *analysis.Pass, expr ast.Expr, typ types.Type) {
	id, ok := expr.(*ast.Ident)
	if !ok || id.Name != "_" || typ == nil {
		return
	}
	if types.AssignableTo(typ, types.Universe.Lookup("error").Type()) {
		pass.Reportf(id.Pos(), "error result explicitly discarded in test fixture or setup")
	}
}

func testSetupAnalyzer() *analysis.Analyzer {
	var limit int
	a := analyzer("testsetupcomplexity", "report test functions exceeding a control-flow nesting limit", func(pass *analysis.Pass) (any, error) {
		testFunctions(pass, func(fn *ast.FuncDecl) {
			depth := nestingDepth(fn.Body)
			if depth > limit {
				pass.Reportf(fn.Name.Pos(), "test %s has control-flow nesting depth %d (limit %d)", fn.Name.Name, depth, limit)
			}
		})
		return nil, nil
	})
	a.Flags.IntVar(&limit, "limit", defaultTestNestingLimit, "maximum control-flow nesting depth")
	return a
}

func nestingDepth(body *ast.BlockStmt) int {
	stack := make([]bool, 0)
	depth, maximum := 0, 0
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			if stack[len(stack)-1] {
				depth--
			}
			stack = stack[:len(stack)-1]
			return true
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		branch := isControlStructure(n)
		stack = append(stack, branch)
		if branch {
			depth++
			maximum = max(maximum, depth)
		}
		return true
	})
	return maximum
}

func isControlStructure(node ast.Node) bool {
	switch node.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		return true
	default:
		return false
	}
}

func testLifecycleAnalyzer() *analysis.Analyzer {
	var trigger, required string
	a := analyzer("testlifecycle", "report tests containing configured triggers without any configured lifecycle call", func(pass *analysis.Pass) (any, error) {
		triggers, requirements := symbolSet(trigger), symbolSet(required)
		if len(triggers) == 0 || len(requirements) == 0 {
			return nil, nil
		}
		testFunctions(pass, func(fn *ast.FuncDecl) {
			var firstTrigger *ast.CallExpr
			foundRequired := false
			inspectCalls(fn.Body, func(call *ast.CallExpr) {
				if firstTrigger == nil && matchingCall(pass, triggers, call) {
					firstTrigger = call
				}
				if matchingCall(pass, requirements, call) {
					foundRequired = true
				}
			})
			if firstTrigger != nil && !foundRequired {
				pass.Reportf(firstTrigger.Pos(), "test %s contains a configured trigger but no configured required lifecycle call", fn.Name.Name)
			}
		})
		return nil, nil
	})
	a.Flags.StringVar(&trigger, "trigger", "", "comma-separated qualified trigger names")
	a.Flags.StringVar(&required, "required", "", "comma-separated qualified lifecycle names; any one satisfies the check")
	return a
}
