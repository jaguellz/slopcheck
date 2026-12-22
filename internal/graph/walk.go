package graph

import (
	"cmp"
	"slices"
	"strings"
)

type route struct {
	Operation
	Path []Edge `json:"path"`
}

type report struct {
	Entry       string   `json:"entry"`
	Operations  []route  `json:"operations"`
	Boundaries  []Edge   `json:"boundaries"`
	Limitations []string `json:"limitations"`
}

func (g *graph) walk(entry, resource string, depth int) report {
	result := report{
		Entry: entry, Operations: []route{}, Boundaries: []Edge{},
		Limitations: []string{
			"Possible static routes in loaded packages only. Branches, interface implementations and callbacks may be infeasible. Routes do not count executions.",
			"One representative path per entry call site or loader per aggregation and operation site.",
			"Immediately invoked literals and direct literal arguments are followed as possible calls. NewLazyFuture registration alone does not establish invocation. Stored callbacks and runtime wiring may be unresolved.",
		},
	}
	if g.loaders != nil {
		result.Limitations = append(result.Limitations,
			"Guarded loader paths replace dispatcher bodies. Other operations in suppressed bodies are omitted.",
			"Deduplication assumes one instance of each loader type per aggregation.",
		)
	}
	seenBounds := make(map[Edge]bool)
	const maxBounds = 100
	if resource != "" {
		result.Limitations = append(result.Limitations, "Resource filter omits boundary inventory.")
	}
	boundary := func(e Edge) {
		if resource != "" || seenBounds[e] || len(seenBounds) > maxBounds {
			return
		}
		seenBounds[e] = true
		if len(seenBounds) > maxBounds {
			result.Limitations = append(result.Limitations, "Boundary inventory truncated.")
			return
		}
		result.Boundaries = append(result.Boundaries, e)
	}
	type state struct {
		name        string
		call        int
		loader      string
		aggregation string
	}
	type step struct {
		state
		path []Edge
	}
	start := state{name: entry}
	queue := []step{{start, []Edge{}}}
	seen := map[state]bool{start: true}
	truncated := false
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		n := g.nodes[cur.name]
		if !n.scanned {
			f := g.funcs[cur.name]
			g.scan(f, cur.name, f.Decl.Body)
		}
		if !n.sorted {
			slices.SortStableFunc(n.edges, func(a, b Edge) int {
				return cmp.Or(cmp.Compare(a.Site, b.Site), cmp.Compare(a.To, b.To), cmp.Compare(a.Kind, b.Kind))
			})
			n.sorted = true
		}
		for _, op := range n.ops {
			if resource == "" || resource == op.Resource {
				result.Operations = append(result.Operations, route{op, cur.path})
			}
		}
		for _, e := range n.boundaries {
			boundary(e)
		}
		for i, e := range n.edges {
			if g.nodes[e.To] == nil {
				boundary(e)
				continue
			}
			next := cur.state
			next.name = e.To
			if len(cur.path) == 0 {
				next.call = i + 1
			}
			switch e.Kind {
			case "selected":
				next.aggregation = e.Site
				fallthrough
			case "dependency", "lazy":
				next.call = 0
				next.loader = e.To
				if i := strings.LastIndexByte(e.To, '.'); i >= 0 && (e.To[i:] == ".Load" || e.To[i:] == ".GetResult") {
					next.loader = e.To[:i]
				}
			}
			if seen[next] {
				continue
			}
			if len(cur.path) >= depth {
				truncated = true
				continue
			}
			seen[next] = true
			queue = append(queue, step{next, append(slices.Clip(cur.path), e)})
		}
	}
	if truncated {
		result.Limitations = append(result.Limitations, "Depth limit truncated traversal.")
	}
	return result
}
