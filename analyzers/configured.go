package analyzers

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
)

const defaultBranchLimit = 5

func repeatedCallAnalyzer(name, doc string) *analysis.Analyzer {
	var config string
	a := analyzer(name, doc, func(pass *analysis.Pass) (any, error) {
		symbols := symbolSet(config)
		if len(symbols) == 0 {
			return nil, nil
		}
		matchingFiles(pass, false, func(file *ast.File) {
			ast.Inspect(file, func(n ast.Node) bool {
				if block, ok := n.(*ast.BlockStmt); ok {
					reportRepeatedCalls(pass, block, symbols)
				}
				return true
			})
		})
		return nil, nil
	})
	a.Flags.StringVar(&config, "symbols", "", "comma-separated qualified function and method names")
	return a
}

func reportRepeatedCalls(pass *analysis.Pass, block *ast.BlockStmt, symbols map[string]bool) {
	seen := make(map[*types.Func][]*ast.CallExpr)
	for _, stmt := range block.List {
		inspectStatementCalls(stmt, func(call *ast.CallExpr) {
			fn := callFunction(pass, call)
			if !matchesFunction(symbols, fn) {
				return
			}
			for _, previous := range seen[fn] {
				if sameCallArguments(pass, previous, call) {
					pass.Reportf(call.Pos(), "repeated call to %s with the same simple arguments in this block", functionName(fn))
					return
				}
			}
			seen[fn] = append(seen[fn], call)
		})
	}
}

func inspectStatementCalls(stmt ast.Stmt, visit func(*ast.CallExpr)) {
	switch stmt := stmt.(type) {
	case *ast.IfStmt:
		if stmt.Init != nil {
			inspectStatementCalls(stmt.Init, visit)
		}
		inspectDirectCalls(stmt.Cond, visit)
	case *ast.AssignStmt, *ast.DeclStmt, *ast.ExprStmt, *ast.ReturnStmt:
		inspectDirectCalls(stmt, visit)
	}
}

func inspectDirectCalls(node ast.Node, visit func(*ast.CallExpr)) {
	ast.Inspect(node, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			visit(n)
		}
		return true
	})
}

func methodReceiver(pass *analysis.Pass, call *ast.CallExpr) ast.Expr {
	if selector, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if selection := pass.TypesInfo.Selections[selector]; selection != nil && selection.Kind() == types.MethodVal {
			return selector.X
		}
	}
	return nil
}

func sameReceiver(pass *analysis.Pass, left, right ast.Expr) bool {
	if left == nil || right == nil {
		return left == right
	}
	if x, ok := ast.Unparen(left).(*ast.SelectorExpr); ok {
		y, ok := ast.Unparen(right).(*ast.SelectorExpr)
		return ok && pass.TypesInfo.ObjectOf(x.Sel) == pass.TypesInfo.ObjectOf(y.Sel) && sameReceiver(pass, x.X, y.X)
	}
	return simpleEqual(pass, left, right)
}

func sameCallArguments(pass *analysis.Pass, left, right *ast.CallExpr) bool {
	if len(left.Args) != len(right.Args) || left.Ellipsis.IsValid() != right.Ellipsis.IsValid() {
		return false
	}
	if !sameReceiver(pass, methodReceiver(pass, left), methodReceiver(pass, right)) {
		return false
	}
	if !types.Identical(pass.TypesInfo.TypeOf(left.Fun), pass.TypesInfo.TypeOf(right.Fun)) || !sameTypeArguments(pass, left.Fun, right.Fun) {
		return false
	}
	for i, arg := range left.Args {
		if !simpleEqual(pass, arg, right.Args[i]) {
			return false
		}
	}
	return true
}

func callTypeArguments(pass *analysis.Pass, expr ast.Expr) *types.TypeList {
	expr = ast.Unparen(expr)
	switch node := expr.(type) {
	case *ast.IndexExpr:
		expr = ast.Unparen(node.X)
	case *ast.IndexListExpr:
		expr = ast.Unparen(node.X)
	}
	switch node := expr.(type) {
	case *ast.Ident:
		return pass.TypesInfo.Instances[node].TypeArgs
	case *ast.SelectorExpr:
		return pass.TypesInfo.Instances[node.Sel].TypeArgs
	default:
		return nil
	}
}

func sameTypeArguments(pass *analysis.Pass, left, right ast.Expr) bool {
	x, y := callTypeArguments(pass, left), callTypeArguments(pass, right)
	if x.Len() != y.Len() {
		return false
	}
	for i := 0; i < x.Len(); i++ {
		if !types.Identical(x.At(i), y.At(i)) {
			return false
		}
	}
	return true
}

func forbiddenAnalyzer(name string, test bool) *analysis.Analyzer {
	var config string
	a := analyzer(name, "report calls to explicitly configured disallowed APIs", func(pass *analysis.Pass) (any, error) {
		symbols := symbolSet(config)
		if len(symbols) == 0 {
			return nil, nil
		}
		matchingFiles(pass, test, func(file *ast.File) {
			inspectCalls(file, func(call *ast.CallExpr) {
				fn := callFunction(pass, call)
				if matchesFunction(symbols, fn) {
					pass.Reportf(call.Pos(), "configured disallowed API %s", functionName(fn))
				}
			})
		})
		return nil, nil
	})
	a.Flags.StringVar(&config, "symbols", "", "comma-separated qualified function and method names")
	return a
}

func transactionAnalyzer() *analysis.Analyzer {
	var transactions, external string
	a := analyzer("txexternalcall", "report configured external calls in literal transaction callbacks", func(pass *analysis.Pass) (any, error) {
		txSymbols, externalSymbols := symbolSet(transactions), symbolSet(external)
		if len(txSymbols) == 0 || len(externalSymbols) == 0 {
			return nil, nil
		}
		matchingFiles(pass, false, func(file *ast.File) {
			reported := make(map[*ast.CallExpr]bool)
			inspectCalls(file, func(call *ast.CallExpr) {
				if !matchingCall(pass, txSymbols, call) {
					return
				}
				for _, arg := range call.Args {
					literal, ok := ast.Unparen(arg).(*ast.FuncLit)
					if !ok {
						continue
					}
					inspectDirectCalls(literal.Body, func(inner *ast.CallExpr) {
						fn := callFunction(pass, inner)
						if !reported[inner] && matchesFunction(externalSymbols, fn) {
							pass.Reportf(inner.Pos(), "configured external call %s inside a transaction callback", functionName(fn))
							reported[inner] = true
						}
					})
				}
			})
		})
		return nil, nil
	})
	a.Flags.StringVar(&transactions, "transactions", "", "comma-separated transaction function and method names")
	a.Flags.StringVar(&external, "external", "", "comma-separated external function and method names")
	return a
}

func handlerAnalyzer() *analysis.Analyzer {
	var config string
	var limit int
	a := analyzer("handlercomplexity", "report configured handler bodies exceeding a branch count limit", func(pass *analysis.Pass) (any, error) {
		symbols := symbolSet(config)
		if len(symbols) == 0 {
			return nil, nil
		}
		functions(pass, false, func(fn *ast.FuncDecl) {
			if !matchesFunction(symbols, pass.TypesInfo.Defs[fn.Name].(*types.Func)) {
				return
			}
			count := branchCount(fn.Body)
			if count > limit {
				pass.Reportf(fn.Name.Pos(), "configured handler %s has %d branches (limit %d)", fn.Name.Name, count, limit)
			}
		})
		return nil, nil
	})
	a.Flags.StringVar(&config, "symbols", "", "comma-separated qualified handler function and method names")
	a.Flags.IntVar(&limit, "limit", defaultBranchLimit, "maximum branch count")
	return a
}

func branchCount(body *ast.BlockStmt) int {
	count := 0
	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			count++
		case *ast.CaseClause:
			if len(node.List) > 0 {
				count++
			}
		case *ast.CommClause:
			if node.Comm != nil {
				count++
			}
		}
		return true
	})
	return count
}
