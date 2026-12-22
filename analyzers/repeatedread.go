package analyzers

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
)

func repeatedReadAnalyzer() *analysis.Analyzer {
	var reads, barriers string
	a := analyzer("repeatedread", "report repeated configured reads with unchanged simple inputs", func(pass *analysis.Pass) (any, error) {
		r := readScan{pass: pass, reads: symbolSet(reads), barriers: symbolSet(barriers)}
		if len(r.reads) == 0 {
			return nil, nil
		}
		r.methods = make(map[*types.Func]*ast.BlockStmt)
		functions(pass, false, func(fn *ast.FuncDecl) {
			if fn.Recv != nil {
				r.methods[pass.TypesInfo.Defs[fn.Name].(*types.Func)] = fn.Body
			}
		})
		functions(pass, false, func(fn *ast.FuncDecl) {
			r.block(fn.Body.List, make(readFacts))
		})
		return nil, nil
	})
	a.Flags.StringVar(&reads, "reads", "", "comma-separated qualified read function and method names")
	a.Flags.StringVar(&barriers, "barriers", "", "comma-separated qualified write, synchronization or lock names")
	return a
}

type readScan struct {
	pass            *analysis.Pass
	reads, barriers map[string]bool
	methods         map[*types.Func]*ast.BlockStmt
	bindings        map[types.Object]readPath
	changed         []readPath
	site            *ast.CallExpr
	reported        bool
	deferredBarrier bool
}

type readPath struct {
	root    types.Object
	fields  string
	literal token.Token
}

func (r *readScan) path(expr ast.Expr) readPath {
	p, _ := r.localPath(expr)
	return r.resolve(p)
}

func (r *readScan) resolve(p readPath) readPath {
	bound, ok := r.bindings[p.root]
	if !ok {
		return p
	}
	for _, changed := range r.changed {
		if changed.overlaps(p) {
			return readPath{}
		}
	}
	if p.fields != "" && bound.root == nil {
		return readPath{}
	}
	bound.fields += p.fields
	return bound
}

func (r *readScan) localPath(expr ast.Expr) (readPath, bool) {
	switch x := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return readPath{root: r.pass.TypesInfo.ObjectOf(x)}, false
	case *ast.SelectorExpr:
		sel := r.pass.TypesInfo.Selections[x]
		if sel == nil {
			if v, ok := r.pass.TypesInfo.ObjectOf(x.Sel).(*types.Var); ok {
				return readPath{root: v}, false
			}
		} else if sel.Kind() == types.FieldVal {
			p, indirect := r.localPath(x.X)
			return p.selectFields(sel), indirect || sel.Indirect()
		}
	case *ast.BasicLit:
		return readPath{literal: x.Kind, fields: x.Value}, false
	}
	return readPath{}, false
}

func (r *readScan) receiver(call *ast.CallExpr) readPath {
	recv := methodReceiver(r.pass, call)
	if recv == nil {
		return readPath{}
	}
	sel := r.pass.TypesInfo.Selections[ast.Unparen(call.Fun).(*ast.SelectorExpr)]
	p, _ := r.localPath(recv)
	return r.resolve(p.selectFields(sel))
}

func (p readPath) selectFields(sel *types.Selection) readPath {
	if p.root == nil {
		return readPath{}
	}
	indices := sel.Index()
	if sel.Kind() == types.MethodVal {
		indices = indices[:len(indices)-1]
	}
	t := sel.Recv()
	for _, index := range indices {
		if ptr, ok := t.Underlying().(*types.Pointer); ok {
			t = ptr.Elem()
		}
		field := t.Underlying().(*types.Struct).Field(index)
		p.fields += "." + field.Name()
		t = field.Type()
	}
	return p
}

type readFact struct {
	fn     *types.Func
	inputs []readPath
	err    readPath
}

type readFacts map[*ast.CallExpr]readFact

func (p readPath) overlaps(other readPath) bool {
	return p.root == other.root && (p.fields == other.fields || strings.HasPrefix(p.fields, other.fields+".") || strings.HasPrefix(other.fields, p.fields+"."))
}

func (r *readScan) write(facts readFacts, expr ast.Expr) {
	if expr == nil || len(facts) == 0 {
		return
	}
	if id, ok := ast.Unparen(expr).(*ast.Ident); ok && id.Name == "_" {
		return
	}
	local, indirect := r.localPath(expr)
	if _, bound := r.bindings[local.root]; bound && !indirect {
		r.changed = append(r.changed, local)
		return
	}
	p := r.resolve(local)
	for p.root == nil {
		selector, ok := ast.Unparen(expr).(*ast.SelectorExpr)
		if !ok {
			break
		}
		expr = selector.X
		p = r.path(expr)
	}
	if p.root == nil {
		clear(facts)
		return
	}
	for call, fact := range facts {
		if p.overlaps(fact.err) {
			fact.err = readPath{}
			facts[call] = fact
		}
		for _, arg := range fact.inputs {
			if p.overlaps(arg) {
				delete(facts, call)
				break
			}
		}
	}
}

func (r *readScan) effects(n ast.Node, facts readFacts) {
	if n == nil || len(facts) == 0 {
		return
	}
	ast.Inspect(n, func(node ast.Node) bool {
		switch x := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeferStmt:
			r.callInputs(x.Call, facts)
			if r.site != nil && matchesFunction(r.barriers, callFunction(r.pass, x.Call)) {
				r.deferredBarrier = true
			}
			return false
		case *ast.CallExpr:
			fn := callFunction(r.pass, x)
			if matchesFunction(r.barriers, fn) {
				clear(facts)
			} else {
				r.helper(x, fn, facts, false)
			}
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				r.write(facts, lhs)
			}
		case *ast.RangeStmt:
			r.write(facts, x.Key)
			r.write(facts, x.Value)
		case *ast.IncDecStmt:
			r.write(facts, x.X)
		}
		return len(facts) != 0
	})
}

func (r *readScan) helper(call *ast.CallExpr, fn *types.Func, facts readFacts, compare bool) {
	body := r.methods[fn]
	if body == nil || r.site != nil || len(facts) == 0 {
		return
	}
	h := *r
	h.site = call
	h.bindings = make(map[types.Object]readPath)
	sig := fn.Signature()
	if recv := methodReceiver(r.pass, call); recv != nil && !sig.Variadic() && len(call.Args) == sig.Params().Len() {
		h.bindings[sig.Recv()] = r.receiver(call)
		for i, arg := range call.Args {
			h.bindings[sig.Params().At(i)] = r.path(arg)
		}
	}
	if compare && len(h.bindings) > 0 {
		h.block(body.List, facts)
	} else {
		h.effects(body, facts)
	}
	if h.deferredBarrier {
		clear(facts)
	}
}

func (r *readScan) callInputs(call *ast.CallExpr, facts readFacts) {
	r.effects(call.Fun, facts)
	for _, arg := range call.Args {
		r.effects(arg, facts)
	}
}

func (r *readScan) call(expr ast.Expr, facts readFacts) {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok {
		r.effects(expr, facts)
		return
	}
	r.callInputs(call, facts)
	fn := callFunction(r.pass, call)
	if fn == nil {
		return
	}
	if matchesFunction(r.barriers, fn) {
		clear(facts)
		return
	}
	if !matchesFunction(r.reads, fn) {
		r.helper(call, fn, facts, true)
		return
	}
	sig := fn.Signature()
	if sig.TypeParams().Len() != 0 || sig.RecvTypeParams().Len() != 0 {
		return
	}
	fact := readFact{fn: fn}
	if sig.Recv() != nil {
		fact.inputs = append(fact.inputs, r.receiver(call))
	}
	for _, arg := range call.Args {
		fact.inputs = append(fact.inputs, r.path(arg))
	}
	if slices.Contains(fact.inputs, readPath{}) {
		return
	}
	for prior, seen := range facts {
		if seen.fn == fn && prior.Ellipsis.IsValid() == call.Ellipsis.IsValid() && slices.Equal(seen.inputs, fact.inputs) {
			site := call
			if r.site != nil {
				if r.reported {
					return
				}
				site = r.site
				r.reported = true
			} else {
				delete(facts, prior)
			}
			r.pass.Reportf(site.Pos(), "repeated read of %s with the same inputs", functionName(fn))
			break
		}
	}
	if r.site == nil {
		facts[call] = fact
	}
}

func (r *readScan) bindError(expr, result ast.Expr, facts readFacts) {
	call, _ := ast.Unparen(expr).(*ast.CallExpr)
	if fact, ok := facts[call]; ok {
		results := fact.fn.Signature().Results()
		if n := results.Len(); n > 0 && types.Identical(results.At(n-1).Type(), types.Universe.Lookup("error").Type()) {
			fact.err = r.path(result)
			facts[call] = fact
		}
	}
}

func (r *readScan) excludeRetries(x *ast.IfStmt, then, other, after readFacts) {
	cond, ok := ast.Unparen(x.Cond).(*ast.BinaryExpr)
	if !ok || (cond.Op != token.NEQ && cond.Op != token.EQL) {
		return
	}
	value, check := cond.X, cond.Y
	if r.pass.TypesInfo.Types[value].IsNil() {
		value, check = check, value
	}
	if !r.pass.TypesInfo.Types[check].IsNil() {
		return
	}
	retry := then
	success, _ := x.Else.(*ast.BlockStmt)
	if cond.Op == token.EQL {
		retry, success = other, x.Body
	}
	path := r.path(value)
	matches := func(_ *ast.CallExpr, f readFact) bool { return path.root != nil && f.err == path }
	maps.DeleteFunc(retry, matches)
	if success != nil && len(success.List) > 0 {
		if _, returns := success.List[len(success.List)-1].(*ast.ReturnStmt); returns {
			maps.DeleteFunc(after, matches)
		}
	}
}

func (r *readScan) branch(stmts []ast.Stmt, facts readFacts) {
	changed := r.changed
	r.block(stmts, facts)
	r.changed = changed
}

func (r *readScan) block(stmts []ast.Stmt, facts readFacts) {
	for _, stmt := range stmts {
		switch x := stmt.(type) {
		case *ast.AssignStmt:
			if len(x.Rhs) == 1 {
				r.call(x.Rhs[0], facts)
				for _, lhs := range x.Lhs {
					r.write(facts, lhs)
				}
				r.bindError(x.Rhs[0], x.Lhs[len(x.Lhs)-1], facts)
			} else {
				r.effects(x, facts)
			}
		case *ast.ExprStmt:
			r.call(x.X, facts)
		case *ast.DeclStmt:
			decl := x.Decl.(*ast.GenDecl)
			if decl.Tok == token.VAR {
				for _, spec := range decl.Specs {
					v := spec.(*ast.ValueSpec)
					if len(v.Values) == 1 {
						r.call(v.Values[0], facts)
						r.bindError(v.Values[0], v.Names[len(v.Names)-1], facts)
					} else {
						r.effects(v, facts)
					}
				}
			}
		case *ast.ReturnStmt:
			if len(x.Results) == 1 {
				r.call(x.Results[0], facts)
			} else {
				r.effects(x, facts)
			}
			return
		case *ast.BranchStmt:
			return
		case *ast.BlockStmt:
			r.block(x.List, facts)
		case *ast.ForStmt:
			r.block(x.Body.List, make(readFacts))
			r.effects(x, facts)
		case *ast.RangeStmt:
			r.block(x.Body.List, make(readFacts))
			r.effects(x, facts)
		case *ast.IfStmt:
			r.effects(x.Init, facts)
			r.effects(x.Cond, facts)
			then := maps.Clone(facts)
			var other readFacts
			if x.Else != nil {
				other = maps.Clone(facts)
			}
			r.excludeRetries(x, then, other, facts)
			r.branch(x.Body.List, then)
			if x.Else != nil {
				r.branch([]ast.Stmt{x.Else}, other)
			}
			r.effects(x.Body, facts)
			r.effects(x.Else, facts)
		case *ast.SwitchStmt:
			r.effects(x.Init, facts)
			r.effects(x.Tag, facts)
			var fallback []ast.Stmt
			for _, clause := range x.Body.List {
				c := clause.(*ast.CaseClause)
				if c.List == nil {
					fallback = c.Body
					continue
				}
				for _, expr := range c.List {
					r.effects(expr, facts)
				}
				r.branch(c.Body, maps.Clone(facts))
			}
			if fallback != nil {
				r.branch(fallback, maps.Clone(facts))
			}
			r.effects(x.Body, facts)
		default:
			r.effects(stmt, facts)
		}
	}
}
