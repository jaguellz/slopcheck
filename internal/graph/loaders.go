package graph

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
)

type loaderGraph struct {
	*graph
	loads     map[types.Type]*Function
	options   map[types.Object][]types.Type
	callbacks map[types.Object][]futureCallback
}

type futureCallback struct {
	f   *Function
	arg ast.Expr
}

func indexLoaders(base *graph) *loaderGraph {
	g := &loaderGraph{
		graph:     base,
		loads:     make(map[types.Type]*Function),
		options:   make(map[types.Object][]types.Type),
		callbacks: make(map[types.Object][]futureCallback),
	}
	for _, f := range g.funcs {
		fn, _ := f.Pkg.TypesInfo.Defs[f.Decl.Name].(*types.Func)
		if fn == nil {
			continue
		}
		sig := fn.Signature()
		if fn.Name() == "Load" && sig.Recv() != nil {
			g.loads[sig.Recv().Type()] = f
		}
		for i := range sig.Params().Len() {
			if opts := aggregatorOptions(sig.Params().At(i).Type()); opts != nil {
				if strings.HasPrefix(fn.Name(), "Aggregate") {
					g.nodes[f.Name].scanned = true
				} else {
					g.filter(f, opts)
				}
				break
			}
		}
		if strings.HasPrefix(fn.Name(), "New") || strings.HasPrefix(fn.Name(), "new") {
			g.bind(f)
		}
	}
	for t, load := range g.loads {
		if needs := g.method(t, "Needs"); needs != nil {
			ast.PreorderStack(needs.Decl.Body, nil, func(n ast.Node, parents []ast.Node) bool {
				if _, ok := n.(*ast.FuncLit); ok {
					return literalCalled(needs, parents, false, needs.Decl.Body.End())
				}
				if lit, ok := n.(*ast.CompositeLit); ok {
					if _, ok := needs.Pkg.TypesInfo.TypeOf(lit).(*types.Slice); !ok {
						return true
					}
					for _, e := range lit.Elts {
						g.link(load.Name, needs, e, needs.Pkg.TypesInfo.TypeOf(e), "dependency")
					}
				}
				return true
			})
		}
	}
	return g
}

func aggregatorOptions(t types.Type) *types.TypeName {
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, ok := t.(*types.Named)
	if ok && named.Obj().Name() == "AggregatorOptions" {
		return named.Obj()
	}
	return nil
}

func (g *loaderGraph) filter(f *Function, opts *types.TypeName) {
	info := f.Pkg.TypesInfo
	sets := make(map[types.Object]bool)
	for _, node := range f.Decl.Body.List {
		branch, ok := node.(*ast.IfStmt)
		if !ok {
			continue
		}
		cond, ok := branch.Cond.(*ast.BinaryExpr)
		if !ok || cond.Op != token.NEQ || !info.Types[cond.Y].IsNil() {
			continue
		}
		field, ok := cond.X.(*ast.SelectorExpr)
		if !ok || aggregatorOptions(info.TypeOf(field.X)) != opts {
			continue
		}
		for _, stmt := range branch.Body.List {
			if a, ok := stmt.(*ast.AssignStmt); ok && len(a.Lhs) == 1 {
				if dest, ok := a.Lhs[0].(*ast.SelectorExpr); ok {
					if id, ok := dest.X.(*ast.Ident); ok {
						sets[info.ObjectOf(id)] = true
					}
					key := info.ObjectOf(field.Sel)
					g.options[key] = append(g.options[key], info.TypeOf(a.Lhs[0]))
				}
			}
		}
	}
	if len(sets) == 0 {
		return
	}
	for _, stmt := range f.Decl.Body.List {
		a, ok := stmt.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
			continue
		}
		id, ok := a.Lhs[0].(*ast.Ident)
		if !ok || !sets[info.ObjectOf(id)] {
			continue
		}
		for n := range ast.Preorder(a.Rhs[0]) {
			if kv, ok := n.(*ast.KeyValueExpr); ok {
				if t := info.TypeOf(kv.Value); t != nil {
					if method, _, _ := types.LookupFieldOrMethod(t, true, nil, "Load"); method != nil {
						g.options[opts] = append(g.options[opts], t)
					}
				}
			}
		}
	}
}

func (g *loaderGraph) collect(f *Function, expr ast.Expr, slot int, fields map[types.Object]bool, seen map[ast.Expr]bool) {
	if seen[expr] {
		return
	}
	seen[expr] = true
	defer delete(seen, expr)
	info := f.Pkg.TypesInfo
	switch e := ast.Unparen(expr).(type) {
	case *ast.UnaryExpr:
		g.collect(f, e.X, 0, fields, seen)
	case *ast.CompositeLit:
		for _, element := range e.Elts {
			kv, ok := element.(*ast.KeyValueExpr)
			if !ok || info.Types[kv.Value].IsNil() {
				continue
			}
			if id, ok := kv.Key.(*ast.Ident); ok {
				fields[info.ObjectOf(id)] = true
			}
		}
	case *ast.Ident:
		g.collectIdent(f, e, fields, seen)
	case *ast.CallExpr:
		fn := callee(f, e)
		if fn == nil {
			return
		}
		builder := g.funcs[symbol(fn)]
		if builder == nil {
			return
		}
		ast.Inspect(builder.Decl.Body, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			if r, ok := n.(*ast.ReturnStmt); ok && slot < len(r.Results) {
				g.collectValue(builder, r.Results, slot, fields, seen)
			}
			return true
		})
	}
}

func (g *loaderGraph) collectIdent(f *Function, e *ast.Ident, fields map[types.Object]bool, seen map[ast.Expr]bool) {
	var callback *ast.FuncLit
	var uses []token.Pos
	ast.PreorderStack(f.Decl.Body, nil, func(n ast.Node, parents []ast.Node) bool {
		if n != e {
			return n.Pos() <= e.Pos() && n.End() > e.Pos()
		}
		for j := len(parents) - 1; j >= 0; j-- {
			lit, ok := parents[j].(*ast.FuncLit)
			if !ok {
				continue
			}
			call, i := literalParent(parents[:j])
			if call == nil {
				continue
			}
			if fn := callee(f, call); fn != nil && fn.Name() == "NewLazyFuture" {
				callback = lit
				uses = futureUses(f, call, parents[:i], false, f.Decl.Body.End())
				break
			}
		}
		return false
	})
	if len(uses) == 0 {
		g.collectWrites(f, e, f.Decl.Body, e.Pos(), nil, fields, seen)
		return
	}
	// The caller's captured values are read at invocation, but writes in the callback
	// are visible only up to the local use.
	for _, use := range uses {
		state := make(map[types.Object]bool)
		g.collectWrites(f, e, f.Decl.Body, use, callback, state, seen)
		g.collectWrites(f, e, callback.Body, e.Pos(), nil, state, seen)
		maps.Copy(fields, state)
	}
}

func (g *loaderGraph) collectWrites(f *Function, e *ast.Ident, body *ast.BlockStmt, until token.Pos, skip *ast.FuncLit, fields map[types.Object]bool, seen map[ast.Expr]bool) {
	info := f.Pkg.TypesInfo
	obj := info.ObjectOf(e)
	walkBranches(body, until, fields, func(n ast.Node, parents []ast.Node) bool {
		if n == skip {
			return false
		}
		if n.End() >= until {
			return true
		}
		switch a := n.(type) {
		case *ast.FuncLit:
			return literalCalled(f, parents, false, until)
		case *ast.ValueSpec:
			for i, name := range a.Names {
				if info.ObjectOf(name) == obj {
					g.collectValue(f, a.Values, i, fields, seen)
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range a.Lhs {
				switch x := ast.Unparen(lhs).(type) {
				case *ast.Ident:
					if info.ObjectOf(x) != obj {
						continue
					}
					if definite(parents, until) {
						clear(fields)
					}
					g.collectValue(f, a.Rhs, i, fields, seen)
				case *ast.SelectorExpr:
					base, ok := ast.Unparen(x.X).(*ast.Ident)
					if !ok || info.ObjectOf(base) != obj {
						continue
					}
					key := info.ObjectOf(x.Sel)
					if i < len(a.Rhs) && info.Types[a.Rhs[i]].IsNil() {
						if definite(parents, until) {
							delete(fields, key)
						}
					} else {
						fields[key] = true
					}
				}
			}
		}
		return true
	})
}

func (g *loaderGraph) collectValue(f *Function, values []ast.Expr, i int, fields map[types.Object]bool, seen map[ast.Expr]bool) {
	slot := 0
	if len(values) == 1 {
		i, slot = 0, i
	}
	if i >= len(values) {
		return
	}
	// A replacement inside one possible branch must not erase the other branches.
	value := make(map[types.Object]bool)
	g.collect(f, values[i], slot, value, seen)
	maps.Copy(fields, value)
}

func walkBranches(body ast.Node, until token.Pos, state map[types.Object]bool, visit func(ast.Node, []ast.Node) bool) {
	var walk func(ast.Node, []ast.Node)
	walk = func(root ast.Node, stack []ast.Node) {
		ast.PreorderStack(root, stack, func(n ast.Node, parents []ast.Node) bool {
			if n.Pos() >= until {
				return false
			}
			// A use on the right still observes the bindings before the assignment.
			var values []ast.Expr
			switch a := n.(type) {
			case *ast.AssignStmt:
				for _, lhs := range a.Lhs {
					walk(lhs, append(parents, a))
				}
				values = a.Rhs
			case *ast.ValueSpec:
				values = a.Values
			}
			if values != nil {
				for _, rhs := range values {
					walk(rhs, append(parents, n))
				}
				visit(n, parents)
				return false
			}
			if !visit(n, parents) {
				return false
			}
			if lit, ok := n.(*ast.FuncLit); ok && lit.End() < until && !immediatelyCalled(lit, parents) {
				// A possible callback can add routes but cannot invalidate the caller's bindings at registration.
				before := maps.Clone(state)
				walk(lit.Body, append(parents, lit))
				maps.Copy(state, before)
				return false
			}
			branch, ok := n.(*ast.IfStmt)
			if !ok {
				return true
			}
			if branch.Init != nil {
				walk(branch.Init, parents)
			}
			walk(branch.Cond, parents)
			parents = append(parents, branch)
			if branch.End() >= until {
				if branch.Else != nil && branch.Else.Pos() <= until {
					walk(branch.Else, parents)
				} else {
					walk(branch.Body, parents)
				}
				return false
			}
			// Each arm starts from the same bindings. Only writes common to all paths kill an old value.
			before := maps.Clone(state)
			walk(branch.Body, parents)
			if branch.Else == nil {
				maps.Copy(state, before)
				return false
			}
			then := maps.Clone(state)
			clear(state)
			maps.Copy(state, before)
			walk(branch.Else, parents)
			maps.Copy(state, then)
			return false
		})
	}
	walk(body, nil)
}

func definite(parents []ast.Node, use token.Pos) bool {
	for _, parent := range parents {
		switch parent.(type) {
		case *ast.CaseClause, *ast.CommClause, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt:
			if parent.End() < use {
				return false
			}
		}
	}
	return true
}

func (g *loaderGraph) method(t types.Type, name string) *Function {
	if t == nil {
		return nil
	}
	obj, _, _ := types.LookupFieldOrMethod(t, true, nil, name)
	if fn, ok := obj.(*types.Func); ok {
		return g.funcs[symbol(fn)]
	}
	return nil
}

func (g *loaderGraph) link(from string, site *Function, n ast.Node, t types.Type, kind string) {
	if t == nil {
		return
	}
	target := g.method(t, "Load")
	if iface, ok := t.Underlying().(*types.Interface); ok {
		if method, _, _ := types.LookupFieldOrMethod(t, false, nil, "Load"); method == nil {
			return
		}
		for typ, load := range g.loads {
			if types.Implements(typ, iface) {
				if target != nil {
					target = nil
					break
				}
				target = load
			}
		}
	}
	at := location(site, n)
	if kind == "selected" {
		at = locationColumn(site, n)
	}
	if target == nil {
		g.nodes[from].edges = append(g.nodes[from].edges, Edge{From: from, To: t.String() + ".Load", Kind: "unresolved", Site: at})
	} else if target.Name != from {
		g.nodes[from].edges = append(g.nodes[from].edges, Edge{From: from, To: target.Name, Kind: kind, Site: at})
	}
}

func (g *loaderGraph) bind(f *Function) {
	ast.PreorderStack(f.Decl.Body, nil, func(n ast.Node, parents []ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return literalCalled(f, parents, false, f.Decl.Body.End())
		}
		a, ok := n.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
			return true
		}
		field, ok := a.Lhs[0].(*ast.SelectorExpr)
		if !ok {
			return true
		}
		call, ok := a.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		if fn := callee(f, call); fn != nil && fn.Name() == "NewLazyFuture" && len(call.Args) > 0 {
			key := f.Pkg.TypesInfo.ObjectOf(field.Sel)
			g.callbacks[key] = append(g.callbacks[key], futureCallback{f, call.Args[0]})
		}
		return true
	})
}

func (g *loaderGraph) scanCall(f *Function, from string, call *ast.CallExpr, fn *types.Func, parents []ast.Node) {
	info := f.Pkg.TypesInfo
	if strings.HasPrefix(fn.Name(), "Aggregate") {
		for _, arg := range call.Args {
			opts := aggregatorOptions(info.TypeOf(arg))
			if opts == nil {
				continue
			}
			fields := make(map[types.Object]bool)
			g.collect(f, arg, 0, fields, make(map[ast.Expr]bool))
			fields[opts] = true
			loads := make(map[types.Type]bool)
			for field := range fields {
				for _, t := range g.options[field] {
					loads[t] = true
				}
			}
			for t := range loads {
				g.link(from, f, call, t, "selected")
			}
		}
	}
	loader := f.Decl.Recv != nil && (f.Decl.Name.Name == "Load" || f.Decl.Name.Name == "GetResult")
	switch fn.Name() {
	case "NewLazyFuture":
		if len(call.Args) > 0 && futureUsed(f, call, parents, loader, f.Decl.Body.End()) {
			g.callback(from, futureCallback{f, call.Args[0]}, "lazy")
		}
	case "GetResult":
		sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !loader || !ok {
			return
		}
		if field, ok := sel.X.(*ast.SelectorExpr); ok {
			for _, cb := range g.callbacks[info.ObjectOf(field.Sel)] {
				g.callback(from, cb, "callback")
			}
		}
	}
}

func (g *loaderGraph) callback(from string, cb futureCallback, kind string) {
	site := location(cb.f, cb.arg)
	var id *ast.Ident
	switch arg := ast.Unparen(cb.arg).(type) {
	case *ast.FuncLit:
		g.literal(cb.f, from, arg, "lazy", site)
		return
	case *ast.SelectorExpr:
		id = arg.Sel
	case *ast.Ident:
		id = arg
	default:
		return
	}
	if target, ok := cb.f.Pkg.TypesInfo.ObjectOf(id).(*types.Func); ok {
		if target.Name() != "GetResult" || target.Signature().Recv() == nil {
			kind = "callback"
		}
		n := g.nodes[from]
		n.edges = append(n.edges, Edge{from, symbol(target), kind, site})
	}
}

func literalParent(parents []ast.Node) (*ast.CallExpr, int) {
	for i := len(parents) - 1; i >= 0; i-- {
		if _, ok := parents[i].(*ast.ParenExpr); ok {
			continue
		}
		call, _ := parents[i].(*ast.CallExpr)
		return call, i
	}
	return nil, 0
}

func immediatelyCalled(lit *ast.FuncLit, parents []ast.Node) bool {
	call, i := literalParent(parents)
	if call == nil || ast.Unparen(call.Fun) != lit {
		return false
	}
	if i > 0 {
		switch parents[i-1].(type) {
		case *ast.DeferStmt, *ast.GoStmt:
			return false
		}
	}
	return true
}

func deferredUntil(f *Function, parents []ast.Node) token.Pos {
	if len(parents) == 0 {
		return token.NoPos
	}
	if _, ok := parents[len(parents)-1].(*ast.DeferStmt); !ok {
		return token.NoPos
	}
	for i := len(parents) - 2; i >= 0; i-- {
		if lit, ok := parents[i].(*ast.FuncLit); ok {
			return lit.End()
		}
	}
	return f.Decl.Body.End()
}

func literalCalled(f *Function, parents []ast.Node, inferEscape bool, until token.Pos) bool {
	call, i := literalParent(parents)
	if call == nil || f.Pkg.TypesInfo.Types[call.Fun].IsType() || deferredUntil(f, parents[:i]) > until {
		return false
	}
	if fn := callee(f, call); fn != nil && fn.Name() == "NewLazyFuture" {
		return futureUsed(f, call, parents[:i], inferEscape, until)
	}
	return true
}

func futureUsed(f *Function, expr *ast.CallExpr, parents []ast.Node, inferEscape bool, until token.Pos) bool {
	return len(futureUses(f, expr, parents, inferEscape, until)) > 0
}

func futureUses(f *Function, expr *ast.CallExpr, parents []ast.Node, inferEscape bool, until token.Pos) []token.Pos {
	if at := futureAccess(f, expr, parents, inferEscape); at.IsValid() && at <= until {
		return []token.Pos{at}
	}
	info := f.Pkg.TypesInfo
	tracked := make(map[types.Object]bool)
	source := func(value ast.Expr) bool {
		value = ast.Unparen(value)
		// Capturing GetResult forwards the dependency to the wrapper's eventual invocation.
		for value != expr {
			call, ok := value.(*ast.CallExpr)
			if !ok {
				break
			}
			value = forwardedReceiver(f, call)
		}
		id, ok := value.(*ast.Ident)
		return value == expr || ok && tracked[info.Uses[id]]
	}
	reachable := func(stack []ast.Node) bool {
		for i, parent := range stack {
			if _, ok := parent.(*ast.FuncLit); ok && parent.Pos() > expr.End() && !literalCalled(f, stack[:i], inferEscape, until) {
				return false
			}
		}
		return true
	}
	var uses []token.Pos
	done := false
	walkBranches(f.Decl.Body, until, tracked, func(n ast.Node, stack []ast.Node) bool {
		if done || n.End() <= expr.Pos() {
			return false
		}
		switch a := n.(type) {
		case *ast.AssignStmt:
			if len(a.Lhs) != len(a.Rhs) {
				return true
			}
			// A parallel assignment reads every source before changing any destination.
			values := make([]bool, len(a.Rhs))
			for i, rhs := range a.Rhs {
				values[i] = source(rhs)
			}
			for i, lhs := range a.Lhs {
				id, ok := ast.Unparen(lhs).(*ast.Ident)
				if !ok {
					continue
				}
				obj := info.ObjectOf(id)
				if obj == nil || tracked[obj] == values[i] || !reachable(stack) {
					continue
				}
				if values[i] {
					tracked[obj] = true
				} else if definite(stack, until) {
					delete(tracked, obj)
				}
			}
		case *ast.ValueSpec:
			for i, name := range a.Names {
				if i < len(a.Values) && source(a.Values[i]) && info.Defs[name] != nil && reachable(stack) {
					tracked[info.Defs[name]] = true
				}
			}
		case *ast.Ident:
			if a.Pos() <= expr.End() || !tracked[info.Uses[a]] {
				return true
			}
			if at := futureAccess(f, a, stack, inferEscape); at.IsValid() && at <= until && reachable(stack) {
				done = at == a.Pos() && definite(stack, until)
				for _, parent := range stack {
					switch parent.(type) {
					case *ast.IfStmt, *ast.FuncLit:
						done = false
					}
				}
				if done {
					uses = slices.DeleteFunc(uses, func(pos token.Pos) bool { return pos >= at })
				}
				uses = append(uses, at)
			}
		}
		return !done
	})
	return uses
}

func forwardedReceiver(f *Function, call *ast.CallExpr) ast.Expr {
	if len(call.Args) == 0 {
		return nil
	}
	cb, ok := ast.Unparen(call.Args[0]).(*ast.SelectorExpr)
	if !ok || cb.Sel.Name != "GetResult" {
		return nil
	}
	if fn := callee(f, call); fn != nil && fn.Name() == "NewLazyFuture" {
		return ast.Unparen(cb.X)
	}
	return nil
}

func futureAccess(f *Function, expr ast.Expr, parents []ast.Node, inferEscape bool) token.Pos {
	at := expr.Pos()
	if _, ok := expr.(*ast.CallExpr); ok {
		at = expr.End()
	}
	for i := len(parents) - 1; i >= 0; i-- {
		switch p := parents[i].(type) {
		case *ast.CallExpr:
			if forwardedReceiver(f, p) == expr {
				expr = p
				continue
			}
			sel, ok := ast.Unparen(p.Fun).(*ast.SelectorExpr)
			if !inferEscape && (!ok || sel.Sel.Name != "GetResult" || ast.Unparen(sel.X) != expr) {
				return token.NoPos
			}
			if exit := deferredUntil(f, parents[:i]); exit.IsValid() {
				return exit
			}
			return at
		case *ast.ReturnStmt:
			if inferEscape {
				return at
			}
			return token.NoPos
		case *ast.AssignStmt:
			for i, rhs := range p.Rhs {
				if rhs.Pos() <= expr.Pos() && expr.End() <= rhs.End() && i < len(p.Lhs) {
					if _, local := ast.Unparen(p.Lhs[i]).(*ast.Ident); inferEscape && !local {
						return at
					}
				}
			}
			return token.NoPos
		case *ast.ValueSpec, ast.Stmt:
			return token.NoPos
		}
	}
	return token.NoPos
}
