package analyzers

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
)

func dbCallInLoopAnalyzer() *analysis.Analyzer {
	var config string
	a := analyzer("dbcallinloop", "report configured database calls in loop bodies", func(pass *analysis.Pass) (any, error) {
		symbols := symbolSet(config)
		if len(symbols) == 0 {
			return nil, nil
		}
		matchingFiles(pass, false, func(file *ast.File) {
			ast.PreorderStack(file, nil, func(n ast.Node, ancestors []ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					fn := callFunction(pass, call)
					if matchesFunction(symbols, fn) && insideLoopBody(ancestors) {
						pass.Reportf(call.Pos(), "configured database call %s inside a loop body", functionName(fn))
					}
				}
				return true
			})
		})
		return nil, nil
	})
	a.Flags.StringVar(&config, "symbols", "", "comma-separated qualified database function and method names")
	return a
}

func insideLoopBody(ancestors []ast.Node) bool {
	for i := len(ancestors) - 2; i >= 0; i-- {
		switch parent := ancestors[i].(type) {
		case *ast.FuncLit:
			return false
		case *ast.ForStmt:
			if parent.Body == ancestors[i+1] {
				return true
			}
		case *ast.RangeStmt:
			if parent.Body == ancestors[i+1] {
				return true
			}
		}
	}
	return false
}

type clientPair struct {
	wrapper string
	raw     string
}

func parseClientPairs(wrappers, raw string) ([]clientPair, error) {
	if wrappers == "" && raw == "" {
		return nil, nil
	}
	wrapperNames, rawNames := strings.Split(wrappers, ","), strings.Split(raw, ",")
	if len(wrapperNames) != len(rawNames) {
		return nil, fmt.Errorf("mixedclientaccess wrappers and raw must have equal numbers of symbols")
	}
	pairs := make([]clientPair, 0, len(wrapperNames))
	seen := make(map[clientPair]bool, len(wrapperNames))
	for i, wrapper := range wrapperNames {
		pair := clientPair{wrapper: strings.TrimSpace(wrapper), raw: strings.TrimSpace(rawNames[i])}
		if pair.wrapper == "" || pair.raw == "" {
			return nil, fmt.Errorf("mixedclientaccess pair %d requires a wrapper and a raw symbol", i+1)
		}
		if pair.wrapper == pair.raw {
			return nil, fmt.Errorf("mixedclientaccess pair %d requires distinct wrapper and raw symbols", i+1)
		}
		if seen[pair] {
			return nil, fmt.Errorf("mixedclientaccess pair %d duplicates an earlier pair", i+1)
		}
		seen[pair] = true
		pairs = append(pairs, pair)
	}
	return pairs, nil
}

func mixedClientAccessAnalyzer() *analysis.Analyzer {
	var wrappers, raw string
	a := analyzer("mixedclientaccess", "report configured wrapper and raw client access in the same function", func(pass *analysis.Pass) (any, error) {
		pairs, err := parseClientPairs(wrappers, raw)
		if err != nil || len(pairs) == 0 {
			return nil, err
		}
		matchingFiles(pass, false, func(file *ast.File) {
			for _, declaration := range file.Decls {
				switch declaration := declaration.(type) {
				case *ast.FuncDecl:
					if declaration.Body != nil {
						reportMixedClientAccess(pass, declaration.Body, pairs)
					}
				case *ast.GenDecl:
					if declaration.Tok != token.VAR {
						continue
					}
					for _, spec := range declaration.Specs {
						for _, value := range spec.(*ast.ValueSpec).Values {
							if literal, ok := ast.Unparen(value).(*ast.FuncLit); ok {
								reportMixedClientAccess(pass, literal.Body, pairs)
							}
						}
					}
				}
			}
		})
		return nil, nil
	})
	a.Flags.StringVar(&wrappers, "wrappers", "", "comma-separated qualified wrapper names paired by position with raw names")
	a.Flags.StringVar(&raw, "raw", "", "comma-separated qualified raw client names paired by position with wrapper names")
	return a
}

func reportMixedClientAccess(pass *analysis.Pass, body *ast.BlockStmt, pairs []clientPair) {
	const (
		wrapperAccess = 1 << iota
		rawAccess
		bothAccesses = wrapperAccess | rawAccess
	)
	seen := make([]int, len(pairs))
	inspectDirectCalls(body, func(call *ast.CallExpr) {
		fn := callFunction(pass, call)
		if fn == nil {
			return
		}
		fn = fn.Origin()
		name, fullName := functionName(fn), fn.FullName()
		for i, pair := range pairs {
			if seen[i] == bothAccesses {
				continue
			}
			var access int
			if name == pair.wrapper || fullName == pair.wrapper {
				access |= wrapperAccess
			}
			if name == pair.raw || fullName == pair.raw {
				access |= rawAccess
			}
			if access == bothAccesses {
				continue
			}
			seen[i] |= access
			if seen[i] == bothAccesses {
				pass.Reportf(call.Pos(), "mixed client access: %s and %s in the same function", pair.wrapper, pair.raw)
			}
		}
	})
}

func redundantRequestValidationAnalyzer() *analysis.Analyzer {
	var handlers, validators string
	a := analyzer("redundantrequestvalidation", "report configured handlers directly validating their own parameters", func(pass *analysis.Pass) (any, error) {
		handlerSymbols, validatorSymbols := symbolSet(handlers), symbolSet(validators)
		if len(handlerSymbols) == 0 || len(validatorSymbols) == 0 {
			return nil, nil
		}
		functions(pass, false, func(handler *ast.FuncDecl) {
			fn, _ := pass.TypesInfo.Defs[handler.Name].(*types.Func)
			if matchesFunction(handlerSymbols, fn) {
				reportParameterValidation(pass, handler.Body, fn.Signature().Params(), validatorSymbols)
			}
		})
		return nil, nil
	})
	a.Flags.StringVar(&handlers, "handlers", "", "comma-separated qualified handler function and method names")
	a.Flags.StringVar(&validators, "validators", "", "comma-separated qualified validator function and method names")
	return a
}

func reportParameterValidation(pass *analysis.Pass, body *ast.BlockStmt, params *types.Tuple, validators map[string]bool) {
	inspectDirectCalls(body, func(call *ast.CallExpr) {
		fn := callFunction(pass, call)
		if !matchesFunction(validators, fn) {
			return
		}
		var argument ast.Expr
		switch {
		case fn.Signature().Recv() == nil && len(call.Args) == 1:
			argument = call.Args[0]
		case len(call.Args) == 0:
			argument = methodReceiver(pass, call)
		}
		ident, ok := ast.Unparen(argument).(*ast.Ident)
		if !ok {
			return
		}
		parameter := pass.TypesInfo.ObjectOf(ident)
		for i := 0; i < params.Len(); i++ {
			if params.At(i) == parameter {
				pass.Reportf(call.Pos(), "configured handler directly validates its request parameter %s via %s", ident.Name, functionName(fn))
				return
			}
		}
	})
}
