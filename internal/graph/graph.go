package graph

import (
	"fmt"
	"go/ast"
	"go/types"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"
)

type Function struct {
	Pkg       *packages.Package
	Decl      *ast.FuncDecl
	Name      string
	Generated bool
}

type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
	Site string `json:"site"`
}

type Operation struct {
	Kind     string `json:"kind"`
	Resource string `json:"resource"`
	Action   string `json:"action"`
	Site     string `json:"site"`
}

func symbol(fn *types.Func) string {
	if fn == nil || fn.Pkg() == nil {
		return ""
	}
	fn = fn.Origin()
	name := fn.Pkg().Path() + "."
	if r := fn.Signature().Recv(); r != nil {
		t := types.Unalias(r.Type())
		if p, ok := t.(*types.Pointer); ok {
			t = types.Unalias(p.Elem())
		}
		if named, ok := t.(*types.Named); ok {
			name += named.Obj().Name() + "."
		}
	}
	return name + fn.Name()
}

func callee(f *Function, c *ast.CallExpr) *types.Func {
	fn, _ := typeutil.Callee(f.Pkg.TypesInfo, c).(*types.Func)
	return fn
}

func location(f *Function, n ast.Node) string {
	pos := f.Pkg.Fset.PositionFor(n.Pos(), false)
	file := pos.Filename
	if mod := f.Pkg.Module; mod != nil && mod.Dir != "" {
		if rel, err := filepath.Rel(mod.Dir, file); err == nil {
			file = rel
		}
	}
	return fmt.Sprintf("%s:%d", filepath.ToSlash(file), pos.Line)
}

func locationColumn(f *Function, n ast.Node) string {
	return fmt.Sprintf("%s:%d", location(f, n), f.Pkg.Fset.PositionFor(n.Pos(), false).Column)
}

type graph struct {
	funcs   map[string]*Function
	methods map[string][]*types.Func
	nodes   map[string]*node
	loaders *loaderGraph
}

type node struct {
	edges      []Edge
	ops        []Operation
	boundaries []Edge
	scanned    bool
	sorted     bool
	lazy       bool
}

func index(pkgs []*packages.Package, loaders bool) *graph {
	g := &graph{
		funcs:   make(map[string]*Function),
		methods: make(map[string][]*types.Func),
		nodes:   make(map[string]*node),
	}
	for _, p := range pkgs {
		for _, file := range p.Syntax {
			generated := ast.IsGenerated(file)
			for _, decl := range file.Decls {
				d, ok := decl.(*ast.FuncDecl)
				if !ok || d.Body == nil || d.Name.Name == "_" {
					continue
				}
				fn := p.TypesInfo.Defs[d.Name].(*types.Func)
				f := &Function{p, d, symbol(fn), generated}
				if d.Recv == nil && fn.Name() == "init" {
					f.Name += "@" + location(f, d)
				}
				if d.Recv != nil {
					receiver := strings.TrimPrefix(f.Name, p.PkgPath+".")
					if generated && (strings.Contains(strings.ToLower(p.Name), "mock") || strings.HasPrefix(strings.ToLower(receiver), "mock")) {
						continue
					}
					g.methods[fn.Name()] = append(g.methods[fn.Name()], fn)
				}
				g.funcs[f.Name] = f
				g.nodes[f.Name] = &node{}
			}
		}
	}
	if loaders {
		g.loaders = indexLoaders(g)
	}
	return g
}

func (g *graph) scan(f *Function, from string, body *ast.BlockStmt) {
	n := g.nodes[from]
	n.scanned = true
	ast.PreorderStack(body, nil, func(x ast.Node, parents []ast.Node) bool {
		if _, ok := x.(*ast.FuncLit); ok {
			return false
		}
		c, ok := x.(*ast.CallExpr)
		if !ok || f.Pkg.TypesInfo.Types[c.Fun].IsType() {
			return true
		}
		site := location(f, c)
		fn := callee(f, c)
		if g.loaders != nil && fn != nil {
			g.loaders.scanCall(f, from, c, fn, parents)
		}
		if fn != nil && fn.Name() == "NewLazyFuture" {
			n.boundaries = append(n.boundaries, Edge{from, symbol(fn), "registration", site})
		} else {
			for _, arg := range c.Args {
				if lit, ok := ast.Unparen(arg).(*ast.FuncLit); ok {
					g.literal(f, from, lit, "callback", site)
				}
			}
		}
		if lit, ok := ast.Unparen(c.Fun).(*ast.FuncLit); ok {
			g.literal(f, from, lit, "closure", site)
		} else if op, ok := classify(f, c); ok {
			n.ops = append(n.ops, op)
		} else {
			g.resolve(f, n, c, from, site)
		}
		return true
	})
}

func (g *graph) literal(f *Function, from string, lit *ast.FuncLit, kind, site string) {
	n := g.nodes[from]
	owner := from
	lazy := kind == "lazy"
	if lazy {
		owner = f.Name
		kind = "callback"
	}
	name := owner + "$" + locationColumn(f, lit)
	n.edges = append(n.edges, Edge{from, name, kind, site})
	if g.nodes[name] == nil {
		g.nodes[name] = &node{lazy: lazy || n.lazy}
		g.scan(f, name, lit.Body)
	}
}

func (g *graph) resolve(f *Function, n *node, c *ast.CallExpr, from, site string) {
	obj := typeutil.Callee(f.Pkg.TypesInfo, c)
	if _, ok := obj.(*types.Builtin); ok {
		return
	}
	fn, ok := obj.(*types.Func)
	if !ok {
		n.boundaries = append(n.boundaries, Edge{from, types.ExprString(c.Fun), "unresolved", site})
		return
	}
	add := func(target *Function, kind string) {
		if target.Generated {
			kind += "-generated"
		}
		n.edges = append(n.edges, Edge{from, target.Name, kind, site})
	}
	sel, _ := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if s := f.Pkg.TypesInfo.Selections[sel]; s != nil {
		if iface, ok := s.Recv().Underlying().(*types.Interface); ok {
			before := len(n.edges)
			for _, method := range g.methods[fn.Name()] {
				recv := method.Signature().Recv().Type()
				if _, ptr := recv.(*types.Pointer); !ptr {
					recv = types.NewPointer(recv)
				}
				if types.Implements(recv, iface) {
					add(g.funcs[symbol(method)], "interface")
				}
			}
			if before == len(n.edges) {
				n.boundaries = append(n.boundaries, Edge{from, symbol(fn), "interface-unresolved", site})
			}
			return
		}
	}
	if target := g.funcs[symbol(fn)]; target != nil {
		if n.lazy && fn.Name() == "GetResult" && fn.Signature().Recv() != nil {
			add(target, "lazy")
		} else {
			add(target, "direct")
		}
	} else {
		n.boundaries = append(n.boundaries, Edge{from, symbol(fn), "external", site})
	}
}
