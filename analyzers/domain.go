package analyzers

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/analysis"
)

func domainAnalyzer() *analysis.Analyzer {
	var config string
	a := analyzer("domainconstant", "report literals assigned or converted to configured domain types with matching constants", func(pass *analysis.Pass) (any, error) {
		domains := symbolSet(config)
		if len(domains) == 0 {
			return nil, nil
		}
		matchingFiles(pass, false, func(file *ast.File) {
			ast.Inspect(file, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.GenDecl:
					if n.Tok == token.CONST {
						return false
					}
				case *ast.CallExpr:
					if len(n.Args) == 1 && pass.TypesInfo.Types[n.Fun].IsType() {
						reportDomainLiteral(pass, domains, n.Args[0], pass.TypesInfo.TypeOf(n))
					}
				case *ast.AssignStmt:
					if len(n.Lhs) == len(n.Rhs) {
						for i, rhs := range n.Rhs {
							reportDomainLiteral(pass, domains, rhs, pass.TypesInfo.TypeOf(n.Lhs[i]))
						}
					}
				case *ast.ValueSpec:
					if len(n.Names) == len(n.Values) {
						for i, value := range n.Values {
							obj := pass.TypesInfo.Defs[n.Names[i]]
							reportDomainLiteral(pass, domains, value, obj.Type())
						}
					}
				}
				return true
			})
		})
		return nil, nil
	})
	a.Flags.StringVar(&config, "types", "", "comma-separated qualified named string types")
	return a
}

func reportDomainLiteral(pass *analysis.Pass, domains map[string]bool, expr ast.Expr, typ types.Type) {
	literal, ok := ast.Unparen(expr).(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING || typ == nil {
		return
	}
	named, ok := types.Unalias(typ).(*types.Named)
	if !ok || !domains[objectName(named.Obj())] {
		return
	}
	basic, ok := named.Underlying().(*types.Basic)
	if !ok || basic.Kind() != types.String {
		return
	}
	value := constant.MakeFromLiteral(literal.Value, token.STRING, 0)
	if canonical := matchingConstant(pass, named, value); canonical != nil {
		pass.Reportf(literal.Pos(), "literal matches domain constant %s; consider using the constant", objectName(canonical))
	}
}

func matchingConstant(pass *analysis.Pass, named *types.Named, value constant.Value) *types.Const {
	pkg := named.Obj().Pkg()
	if pkg == nil {
		return nil
	}
	packages := []*types.Package{pkg}
	if pkg != pass.Pkg {
		packages = append(packages, pass.Pkg)
	}
	for _, p := range packages {
		for _, name := range p.Scope().Names() {
			c, ok := p.Scope().Lookup(name).(*types.Const)
			if ok && (p == pass.Pkg || c.Exported()) && types.Identical(c.Type(), named) && constant.Compare(c.Val(), token.EQL, value) {
				return c
			}
		}
	}
	return nil
}
