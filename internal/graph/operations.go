package graph

import (
	"go/ast"
	"go/constant"
	"go/types"
	"regexp"
	"strings"
)

func classify(f *Function, c *ast.CallExpr) (Operation, bool) {
	fn := callee(f, c)
	if fn == nil || fn.Pkg() == nil {
		return Operation{}, false
	}
	name := fn.Name()
	recv := fn.Signature().Recv()
	var op Operation
	switch {
	case fn.Pkg().Path() == "net/http" && (recv == nil || recv.Type().String() == "*net/http.Client"):
		switch name {
		case "Do", "Get", "Post", "PostForm", "Head":
			op = Operation{Kind: "http", Resource: symbol(fn), Action: name}
		}
	case fn.Pkg().Name() == "redis" && recv != nil:
		switch name {
		case "MGet", "Get", "Set", "MSet", "SetNX", "Del", "HGet", "HSet", "HMGet", "HGetAll", "Exists", "Expire", "Incr", "Decr":
			op = Operation{Kind: "redis", Resource: symbol(fn), Action: name}
		}
	case name == "Invoke" && len(c.Args) >= 2 && (f.Generated || fn.Pkg().Path() == "google.golang.org/grpc"):
		method := stringValue(f, c.Args[1])
		service, action, ok := strings.Cut(strings.TrimPrefix(method, "/"), "/")
		if ok && strings.HasPrefix(method, "/") && service != "" && action != "" && !strings.Contains(action, "/") {
			op = Operation{Kind: "grpc", Resource: method, Action: action}
		}
	default:
		op = sqlOperation(f, c, fn)
	}
	if op.Kind == "" {
		return Operation{}, false
	}
	op.Site = location(f, c)
	return op, true
}

func stringValue(f *Function, expr ast.Expr) string {
	v := f.Pkg.TypesInfo.Types[expr].Value
	if v != nil && v.Kind() == constant.String {
		return constant.StringVal(v)
	}
	return ""
}

func sqlOperation(f *Function, c *ast.CallExpr, fn *types.Func) Operation {
	index := 0
	switch fn.Name() {
	case "Exec", "Execx", "ExecContext", "Query", "QueryContext", "QueryRow", "QueryRowContext", "QueryRows", "Queryx", "QueryxRow", "QueryxRows":
	case "Select", "Selectx", "SelectContext", "Get", "Getx", "GetContext":
		index++
	default:
		return Operation{}
	}
	params := fn.Signature().Params()
	if params.Len() > 0 && params.At(0).Type().String() == "context.Context" {
		index++
	}
	if index >= len(c.Args) {
		return Operation{}
	}
	return traceSQL(f, c.Args[index])
}

var (
	sqlStatement = regexp.MustCompile(`(?i)^\s*(select\b|insert\s+into\s+|update\s+|delete\s+from\s+)`)
	selectToken  = regexp.MustCompile("(?i)'[^']*'|\"[^\"]*\"|`[^`]*`|(?s:\\$\\$.*?\\$\\$)|\\bis\\s+(?:not\\s+)?distinct\\s+from\\b|[()]|\\bfrom\\s+")
	sqlTable     = regexp.MustCompile(`^[^\s(;,]+`)
)

func literalSQL(query string) Operation {
	prefix := sqlStatement.FindString(query)
	if prefix == "" {
		return Operation{}
	}
	action := strings.ToUpper(strings.Fields(prefix)[0])
	query = query[len(prefix):]
	if action == "SELECT" {
		depth := 0
		for _, pos := range selectToken.FindAllStringIndex(query, -1) {
			switch query[pos[0]] {
			case '(':
				depth++
			case ')':
				depth--
			case 'f', 'F':
				if depth == 0 {
					return tableOperation(action, sqlTable.FindString(query[pos[1]:]))
				}
			}
		}
		return Operation{}
	}
	return tableOperation(action, sqlTable.FindString(query))
}

func tableOperation(action, table string) Operation {
	if fields := strings.Fields(table); len(fields) > 0 {
		name := fields[0]
		name = strings.Trim(name[strings.LastIndexByte(name, '.')+1:], "\"`")
		if name != "" {
			return Operation{Kind: "sql", Resource: name, Action: action}
		}
	}
	return Operation{}
}

func traceSQL(f *Function, expr ast.Expr) Operation {
	for expr != nil {
		if query := stringValue(f, expr); query != "" {
			return literalSQL(query)
		}
		switch e := ast.Unparen(expr).(type) {
		case *ast.Ident:
			expr = assignedValue(f, e)
		case *ast.CallExpr:
			if sel, ok := e.Fun.(*ast.SelectorExpr); ok && f.Pkg.TypesInfo.Selections[sel] != nil {
				if sel.Sel.Name == "From" && len(e.Args) > 0 {
					return tableOperation("SELECT", stringValue(f, e.Args[0]))
				}
				expr = sel.X
				continue
			}
			result := f.Pkg.TypesInfo.TypeOf(e)
			if len(e.Args) == 0 || result == nil || !types.Identical(f.Pkg.TypesInfo.TypeOf(e.Args[0]), result) {
				return Operation{}
			}
			expr = e.Args[0]
		default:
			return Operation{}
		}
	}
	return Operation{}
}

func assignedValue(f *Function, id *ast.Ident) ast.Expr {
	info := f.Pkg.TypesInfo
	obj := info.ObjectOf(id)
	var value ast.Expr
	ast.Inspect(f.Decl.Body, func(n ast.Node) bool {
		if n == nil || n.Pos() >= id.Pos() {
			return false
		}
		switch stmt := n.(type) {
		case *ast.FuncLit:
			return stmt.End() > id.Pos()
		case *ast.AssignStmt:
			if stmt.End() >= id.Pos() {
				return true
			}
			for i, lhs := range stmt.Lhs {
				if v, ok := lhs.(*ast.Ident); ok && info.ObjectOf(v) == obj {
					value = nil
					if i < len(stmt.Rhs) {
						value = stmt.Rhs[i]
					}
				}
			}
		case *ast.ValueSpec:
			for i, name := range stmt.Names {
				if info.ObjectOf(name) == obj && i < len(stmt.Values) {
					value = stmt.Values[i]
				}
			}
		}
		return true
	})
	return value
}
