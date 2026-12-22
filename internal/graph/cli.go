package graph

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"golang.org/x/tools/go/packages"
)

func Run(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("graph", flag.ContinueOnError)
	entry := flags.String("entry", "", "fully qualified package/path.Function or package/path.Type.Method")
	resource := flags.String("resource", "", "exact resource name")
	depth := flags.Int("depth", 32, "maximum call depth")
	loaders := flags.Bool("loaders", false, "include guarded loader edges")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *entry == "" || *depth < 0 {
		return fmt.Errorf("graph requires -entry and nonnegative -depth")
	}
	patterns := flags.Args()
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadSyntax | packages.NeedModule}, patterns...)
	if err != nil {
		return err
	}
	for _, p := range pkgs {
		if len(p.Errors) > 0 {
			return p.Errors[0]
		}
		if p.IllTyped {
			return fmt.Errorf("graph: ill-typed package or dependency of %s", p.PkgPath)
		}
	}
	g := index(pkgs, *loaders)
	if g.funcs[*entry] == nil {
		return fmt.Errorf("graph: entry %q not found in loaded packages", *entry)
	}
	return json.NewEncoder(out).Encode(g.walk(*entry, *resource, *depth))
}
