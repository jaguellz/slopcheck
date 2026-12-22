package analyzers

import (
	"go/ast"
	"go/types"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

const testingTName = "testing.T"

func All() []*analysis.Analyzer {
	return []*analysis.Analyzer{
		analyzer("trivialwrapper", "report unexported functions that only forward their arguments", runTrivialWrapper),
		analyzer("singleuseinterface", "report private package interfaces referenced exactly once", runSingleUseInterface),
		analyzer("overengineeredhelper", "report short private helpers referenced exactly once", runOverengineeredHelper),
		analyzer("structuralduplicate", "report identical nontrivial function bodies", runStructuralDuplicate),
		analyzer("redundantcheck", "report identical immediately nested simple conditions", runRedundantCheck),
		repeatedCallAnalyzer("duplicatevalidation", "report repeated configured validation calls"),
		repeatedCallAnalyzer("repeatedfetch", "report repeated configured fetch calls"),
		repeatedReadAnalyzer(),
		dbCallInLoopAnalyzer(),
		mixedClientAccessAnalyzer(),
		redundantRequestValidationAnalyzer(),
		transactionAnalyzer(),
		lockExternalCallAnalyzer(),
		domainAnalyzer(),
		forbiddenAnalyzer("forbiddenapi", false),
		handlerAnalyzer(),
		assertSelfAnalyzer(),
		analyzer("testfixtureerror", "report explicit discards of error results in test files", runFixtureError),
		testSetupAnalyzer(),
		analyzer("testduplicate", "report identical nontrivial test bodies", runTestDuplicate),
		analyzer("testmanualparallelism", "report manual test goroutines launched directly in loop bodies", runTestManualParallelism),
		testLifecycleAnalyzer(),
		forbiddenAnalyzer("testforbiddenapi", true),
	}
}

func analyzer(name, doc string, run func(*analysis.Pass) (any, error)) *analysis.Analyzer {
	return &analysis.Analyzer{Name: name, Doc: doc, Run: run}
}

func matchingFiles(pass *analysis.Pass, test bool, visit func(*ast.File)) {
	for _, file := range pass.Files {
		if strings.HasSuffix(pass.Fset.PositionFor(file.Pos(), false).Filename, "_test.go") == test {
			visit(file)
		}
	}
}

func functions(pass *analysis.Pass, test bool, visit func(*ast.FuncDecl)) {
	matchingFiles(pass, test, func(file *ast.File) {
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
				visit(fn)
			}
		}
	})
}

func testFunctions(pass *analysis.Pass, visit func(*ast.FuncDecl)) {
	functions(pass, true, func(fn *ast.FuncDecl) {
		if isTestFunction(pass, fn) {
			visit(fn)
		}
	})
}

func isTestFunction(pass *analysis.Pass, fn *ast.FuncDecl) bool {
	if fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") {
		return false
	}
	suffix := strings.TrimPrefix(fn.Name.Name, "Test")
	if first, _ := utf8.DecodeRuneInString(suffix); unicode.IsLower(first) {
		return false
	}
	sig := pass.TypesInfo.Defs[fn.Name].(*types.Func).Signature()
	if sig.Params().Len() != 1 || sig.Results().Len() != 0 || sig.TypeParams().Len() != 0 {
		return false
	}
	ptr, ok := sig.Params().At(0).Type().(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := types.Unalias(ptr.Elem()).(*types.Named)
	return ok && objectName(named.Obj()) == testingTName
}

func symbolSet(value string) map[string]bool {
	result := make(map[string]bool)
	for _, item := range strings.Split(value, ",") {
		if name := strings.TrimSpace(item); name != "" {
			result[name] = true
		}
	}
	return result
}

func objectName(obj types.Object) string {
	if obj == nil || obj.Pkg() == nil {
		return ""
	}
	return obj.Pkg().Path() + "." + obj.Name()
}

func functionName(fn *types.Func) string {
	if fn == nil || fn.Pkg() == nil {
		return ""
	}
	if recv := fn.Signature().Recv(); recv != nil {
		if name := receiverTypeName(recv.Type()); name != "" {
			return name + "." + fn.Name()
		}
		return ""
	}
	return objectName(fn)
}

func receiverTypeName(typ types.Type) string {
	typ = types.Unalias(typ)
	if ptr, ok := typ.(*types.Pointer); ok {
		typ = types.Unalias(ptr.Elem())
	}
	if named, ok := typ.(*types.Named); ok {
		return objectName(named.Obj())
	}
	return ""
}

func matchesFunction(symbols map[string]bool, fn *types.Func) bool {
	return fn != nil && (symbols[functionName(fn.Origin())] || symbols[fn.Origin().FullName()])
}

func matchingCall(pass *analysis.Pass, symbols map[string]bool, call *ast.CallExpr) bool {
	return matchesFunction(symbols, callFunction(pass, call))
}

func callFunction(pass *analysis.Pass, call *ast.CallExpr) *types.Func {
	fn, _ := typeutil.Callee(pass.TypesInfo, call).(*types.Func)
	return fn
}

func simpleEqual(pass *analysis.Pass, left, right ast.Expr) bool {
	switch x := ast.Unparen(left).(type) {
	case *ast.Ident:
		y, ok := ast.Unparen(right).(*ast.Ident)
		return ok && pass.TypesInfo.ObjectOf(x) != nil && pass.TypesInfo.ObjectOf(x) == pass.TypesInfo.ObjectOf(y)
	case *ast.BasicLit:
		y, ok := ast.Unparen(right).(*ast.BasicLit)
		return ok && x.Kind == y.Kind && x.Value == y.Value
	default:
		return false
	}
}

func inspectCalls(node ast.Node, visit func(*ast.CallExpr)) {
	ast.Inspect(node, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			visit(call)
		}
		return true
	})
}
