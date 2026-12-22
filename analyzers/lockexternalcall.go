package analyzers

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
)

func lockExternalCallAnalyzer() *analysis.Analyzer {
	var config string
	a := analyzer("lockexternalcall", "report configured external calls while holding a mutex", func(pass *analysis.Pass) (any, error) {
		symbols := symbolSet(config)
		if len(symbols) == 0 {
			return nil, nil
		}
		matchingFiles(pass, false, func(file *ast.File) {
			ast.Inspect(file, func(n ast.Node) bool {
				switch block := n.(type) {
				case *ast.BlockStmt:
					reportLockedCalls(pass, block.List, symbols)
				case *ast.CaseClause:
					reportLockedCalls(pass, block.Body, symbols)
				case *ast.CommClause:
					reportLockedCalls(pass, block.Body, symbols)
				}
				return true
			})
		})
		return nil, nil
	})
	a.Flags.StringVar(&config, "symbols", "", "comma-separated external function and method names")
	return a
}

func reportLockedCalls(pass *analysis.Pass, stmts []ast.Stmt, symbols map[string]bool) {
	paths := readScan{pass: pass}
	held := make(map[readPath]bool)
	for _, stmt := range stmts {
		expr, _ := stmt.(*ast.ExprStmt)
		if len(held) == 0 && expr == nil {
			continue
		}
		var init *ast.AssignStmt
		if branch, ok := stmt.(*ast.IfStmt); ok {
			init, _ = branch.Init.(*ast.AssignStmt)
		}
		ast.Inspect(stmt, func(n ast.Node) bool {
			switch n.(type) {
			case *ast.FuncLit, *ast.DeferStmt:
				return false
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn := callFunction(pass, call)
			switch functionName(fn) {
			case "sync.Mutex.Lock", "sync.RWMutex.Lock":
				if expr != nil && ast.Unparen(expr.X) == call {
					if recv := paths.receiver(call); recv.root != nil {
						held[recv] = true
					}
				}
			case "sync.Mutex.Unlock", "sync.RWMutex.Unlock":
				delete(held, paths.receiver(call))
			default:
				if len(held) == 0 || !matchesFunction(symbols, fn) {
					return true
				}
				switch stmt.(type) {
				case *ast.ExprStmt, *ast.AssignStmt, *ast.ReturnStmt:
				default:
					if init == nil || call.Pos() < init.Rhs[0].Pos() || call.End() > init.End() {
						return true
					}
				}
				pass.Reportf(call.Pos(), "configured external call %s while holding a mutex", functionName(fn))
			}
			return true
		})
	}
}
