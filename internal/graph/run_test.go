package graph_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jaguellz/slopcheck/internal/graph"
)

const (
	fixtures = "github.com/jaguellz/slopcheck/internal/graph/testdata/"
	shop     = fixtures + "shop"
	clients  = fixtures + "clients"
)

type edge struct{ From, To, Kind, Site string }
type operation struct {
	Kind, Resource, Action, Site string
	Path                         []edge
}
type report struct {
	Entry       string
	Operations  []operation
	Boundaries  []edge
	Limitations []string
}

func run(t *testing.T, pattern, entry string, flags ...string) report {
	t.Helper()
	args := append([]string{"-entry", entry}, flags...)
	var out bytes.Buffer
	if err := graph.Run(append(args, pattern), &out); err != nil {
		t.Fatal(err)
	}
	var got report
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid graph output %q: %v", out.String(), err)
	}
	if got.Entry != entry {
		t.Fatalf("entry = %q, want %q", got.Entry, entry)
	}
	return got
}

func TestSharedQuery(t *testing.T) {
	t.Parallel()
	const entry = shop + ".Service.Fetch"
	const target = shop + "/warehouse.Service.Fetch"
	got := run(t, "./testdata/shop/...", entry)
	helpers := map[string]bool{shop + ".Service.local": true, shop + ".Service.regional": true}
	for _, op := range got.Operations {
		if op.Kind != "sql" || op.Action != "SELECT" || op.Resource != "inventory" ||
			!strings.HasSuffix(op.Site, "warehouse/warehouse.go:24") {
			t.Fatalf("unexpected operation: %+v", op)
		}
		if len(op.Path) != 2 {
			t.Fatalf("want two edges, got %+v", op.Path)
		}
		first, second := op.Path[0], op.Path[1]
		if first.From != entry || !helpers[first.To] || second.From != first.To || second.To != target ||
			first.Kind != "direct" || second.Kind != "direct" || first.Site == "" || second.Site == "" {
			t.Fatalf("unexpected or repeated path: %+v", op.Path)
		}
		delete(helpers, first.To)
	}
	if len(helpers) != 0 {
		t.Errorf("missing paths via %v", helpers)
	}
	for _, b := range got.Boundaries {
		if b.From == entry && b.To == "fmt.Println" && b.Kind == "external" && b.Site != "" {
			return
		}
	}
	t.Errorf("missing external fmt.Println boundary in %+v", got.Boundaries)
}

func TestResourceFilter(t *testing.T) {
	t.Parallel()
	got := run(t, "./testdata/shop/...", shop+".Service.Fetch", "-resource", "discarded")
	if len(got.Operations) != 0 {
		t.Errorf("unused query reported: %+v", got.Operations)
	}
}

func TestSQLLiteralTables(t *testing.T) {
	t.Parallel()
	got := run(t, "./testdata/shop/...", shop+".Catalog")
	want := map[string]string{
		"products": "SELECT", "categories": "SELECT",
		"orders": "INSERT", "inventory": "UPDATE", "drafts": "DELETE",
	}
	for _, op := range got.Operations {
		if action, ok := want[op.Resource]; !ok || op.Kind != "sql" || op.Action != action || op.Site == "" {
			t.Fatalf("unexpected SQL operation: %+v", op)
		}
		delete(want, op.Resource)
	}
	if len(want) != 0 {
		t.Errorf("missing SQL operations: %v", want)
	}

	changes := run(t, "./testdata/shop/...", shop+".ProductChanges")
	sites := map[string]bool{}
	for _, op := range changes.Operations {
		if op.Kind != "sql" || op.Action != "SELECT" || op.Resource != "products" || op.Site == "" || sites[op.Site] {
			t.Fatalf("unexpected product query: %+v", op)
		}
		sites[op.Site] = true
	}
	if len(sites) != 3 {
		t.Errorf("want all three product queries: %+v", changes.Operations)
	}
}

func TestTypedClients(t *testing.T) {
	t.Parallel()
	const entry = clients + ".Refresh"
	got := run(t, "./testdata/clients/...", entry)
	want := map[string]string{"grpc": "List", "http": "Do", "redis": "MGet"}
	for _, op := range got.Operations {
		action, ok := want[op.Kind]
		if !ok || op.Action != action || op.Resource == "" || op.Site == "" {
			t.Fatalf("unexpected client operation: %+v", op)
		}
		if op.Kind == "grpc" && (op.Resource != "/store.Catalog/List" || len(op.Path) != 1 ||
			op.Path[0].From != entry || op.Path[0].To != clients+".catalogClient.List" ||
			!strings.HasPrefix(op.Path[0].Kind, "interface")) {
			t.Fatalf("generated client path: %+v", op)
		}
		delete(want, op.Kind)
	}
	if len(want) != 0 {
		t.Errorf("missing client operations %v", want)
	}
}

func TestUnknownEntry(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := graph.Run([]string{"-entry", shop + ".Missing.Fetch", "./testdata/shop/..."}, &out); err == nil {
		t.Fatalf("accepted unknown entry: %s", out.String())
	}
}

func TestLoaderSelection(t *testing.T) {
	t.Parallel()
	const pattern = "./testdata/shop/..."
	if got := run(t, pattern, shop+".Stock"); len(got.Operations) != 0 {
		t.Fatalf("loader behavior without opt-in: %+v", got.Operations)
	}
	prices := run(t, pattern, shop+".Prices", "-loaders")
	if len(prices.Operations) != 1 || prices.Operations[0].Resource != "prices" {
		t.Fatalf("prices only: %+v", prices.Operations)
	}
	stock := run(t, pattern, shop+".Stock", "-loaders")
	if len(stock.Operations) != 2 {
		t.Fatalf("want stock and dependency only: %+v", stock.Operations)
	}
	var seenPrices, seenStock bool
	for _, op := range stock.Operations {
		switch op.Resource {
		case "stock_levels":
			checkStockPath(t, op, shop+".stockLoader.Load", "direct")
			seenStock = true
		case "prices":
			if op.Kind != "sql" || op.Action != "SELECT" || len(op.Path) != 2 ||
				op.Path[0].Kind != "selected" || op.Path[0].To != shop+".stockLoader.Load" ||
				op.Path[1].From != op.Path[0].To || op.Path[1].Kind != "dependency" || op.Path[1].To != shop+".pricesLoader.Load" {
				t.Fatalf("unexpected dependency path: %+v", op)
			}
			seenPrices = true
		}
	}
	if !seenPrices || !seenStock {
		t.Errorf("missing loader operation: %+v", stock.Operations)
	}
	restock := run(t, pattern, shop+".Restock", "-loaders")
	if len(restock.Operations) != 1 {
		t.Fatalf("lazy result should not run stock.Load dependencies: %+v", restock.Operations)
	}
	checkStockPath(t, restock.Operations[0], shop+".restockLoader.Load", "lazy")
}

func checkStockPath(t *testing.T, op operation, selected, access string) {
	t.Helper()
	p := op.Path
	if op.Kind != "sql" || op.Action != "SELECT" || op.Resource != "stock_levels" || len(p) != 3 ||
		p[0].Kind != "selected" || p[0].To != selected ||
		p[1].Kind != access || p[1].From != selected || p[1].To != shop+".stockLoader.GetResult" ||
		p[2].Kind != "callback" || p[2].From != p[1].To || p[2].To != shop+".stockLoader.fetch" {
		t.Fatalf("unexpected lazy result path: %+v", op)
	}
}

func TestLoaderInstances(t *testing.T) {
	t.Parallel()
	const pattern = "./testdata/shop/..."
	for _, entry := range []string{
		shop + ".Both", shop + ".StockAndRestock", shop + ".ChangeBeforeAggregation", shop + ".ChangeThenAggregate",
	} {
		got := run(t, pattern, entry, "-loaders")
		count := make(map[string]int)
		for _, op := range got.Operations {
			if op.Kind != "sql" || op.Action != "SELECT" {
				t.Fatalf("%s: unexpected operation: %+v", entry, op)
			}
			if op.Resource == "stock_levels" && (len(op.Path) == 0 || op.Path[len(op.Path)-1].To != shop+".stockLoader.fetch" || op.Path[len(op.Path)-1].Kind != "callback") {
				t.Fatalf("%s: missing stock callback: %+v", entry, op)
			}
			count[op.Resource]++
		}
		if len(count) != 2 || count["prices"] != 1 || count["stock_levels"] != 1 {
			t.Errorf("%s: expected one operation per loader: %+v", entry, got.Operations)
		}
	}
	twice := run(t, pattern, shop+".Twice", "-loaders")
	sites := map[string]map[string]bool{}
	for _, op := range twice.Operations {
		if len(op.Path) == 0 || op.Path[0].Kind != "selected" || op.Path[0].Site == "" {
			t.Fatalf("missing aggregate call site: %+v", op)
		}
		site := op.Path[0].Site
		if sites[site] == nil {
			sites[site] = map[string]bool{}
		}
		if sites[site][op.Resource] {
			t.Fatalf("repeated loader at %s: %+v", site, op)
		}
		sites[site][op.Resource] = true
	}
	if len(sites) != 2 {
		t.Fatalf("want two aggregate call sites: %v", sites)
	}
	for site, resources := range sites {
		if len(resources) != 2 || !resources["prices"] || !resources["stock_levels"] {
			t.Errorf("wrong operations at %s: %v", site, resources)
		}
	}
}

func TestLazyLoaderCallbacks(t *testing.T) {
	t.Parallel()
	const entry = shop + ".Discounts"
	got := run(t, "./testdata/shop/...", entry, "-loaders")
	if len(got.Operations) != 1 {
		t.Fatalf("want only the invoked future's query: %+v", got.Operations)
	}
	op := got.Operations[0]
	if op.Kind != "sql" || op.Action != "SELECT" || op.Resource != "discounts" || op.Site == "" ||
		len(op.Path) == 0 || op.Path[0].Kind != "selected" || op.Path[0].From != entry || op.Path[0].To != shop+".discountsLoader.Load" {
		t.Fatalf("unexpected future query path: %+v", op)
	}

	offers := run(t, "./testdata/shop/...", shop+".CurrentOffers", "-loaders")
	if len(offers.Operations) != 1 || offers.Operations[0].Kind != "sql" ||
		offers.Operations[0].Action != "SELECT" || offers.Operations[0].Resource != "offers" {
		t.Fatalf("want only the entry's invoked future query: %+v", offers.Operations)
	}
}

func TestFutureAssignments(t *testing.T) {
	t.Parallel()
	for _, entry := range []string{shop + ".OfferSources", shop + ".offersLoader.Load"} {
		checkFutureQueries(t, entry, "offers", "coupons", "local_offers", "regional_offers")
	}
	checkFutureQueries(t, shop+".FutureOrder", "before_assignment", "captured_receiver", "before_reset")
}

func checkFutureQueries(t *testing.T, entry string, tables ...string) {
	t.Helper()
	got := run(t, "./testdata/shop/...", entry, "-loaders")
	want := make(map[string]bool, len(tables))
	for _, table := range tables {
		want[table] = true
	}
	for _, op := range got.Operations {
		if op.Kind != "sql" || op.Action != "SELECT" || !want[op.Resource] {
			t.Fatalf("%s: unexpected future query: %+v", entry, op)
		}
		delete(want, op.Resource)
	}
	if len(want) != 0 {
		t.Errorf("%s: missing future queries: %v", entry, want)
	}
}

func TestLoaderOptionAssignments(t *testing.T) {
	t.Parallel()
	const pattern = "./testdata/shop/..."
	for _, entry := range []string{
		shop + ".DeclaredOptions", shop + ".ClearInSibling", shop + ".ReplaceInSibling",
		shop + ".ClosureOptions", shop + ".ChangeAfterAggregation", shop + ".DeferredChange",
		shop + ".AggregateThenChange",
		shop + ".DeferredAggregate", shop + ".ForwardedAggregate", shop + ".DeferredFutureChange",
		shop + ".NestedForwardedAggregate",
	} {
		got := run(t, pattern, entry, "-loaders")
		if len(got.Operations) != 1 || got.Operations[0].Resource != "prices" {
			t.Fatalf("%s: want only the prices selection: %+v", entry, got.Operations)
		}
	}
	replaced := selectionSites(t, run(t, pattern, shop+".ReplaceOptions", "-loaders"))
	if !strings.HasSuffix(replaced["stock_levels"], "shop/loaders.go:155:2") ||
		!strings.HasSuffix(replaced["prices"], "shop/loaders.go:158:2") {
		t.Errorf("want restock before replacement and prices after: %v", replaced)
	}
	conditional := selectionSites(t, run(t, pattern, shop+".ConditionalOptions", "-loaders"))
	if conditional["stock_levels"] != conditional["prices"] {
		t.Errorf("want both possible selections at one site: %v", conditional)
	}
}

func selectionSites(t *testing.T, got report) map[string]string {
	t.Helper()
	sites := map[string]string{}
	for _, op := range got.Operations {
		if len(op.Path) == 0 || op.Path[0].Kind != "selected" || op.Path[0].Site == "" {
			t.Fatalf("%s: missing selection: %+v", got.Entry, op)
		}
		switch op.Resource {
		case "stock_levels":
			checkStockPath(t, op, shop+".restockLoader.Load", "lazy")
		case "prices":
			if op.Path[0].To != shop+".pricesLoader.Load" {
				t.Fatalf("%s: want selected prices: %+v", got.Entry, op)
			}
		default:
			t.Fatalf("%s: unexpected operation: %+v", got.Entry, op)
		}
		sites[op.Resource] = op.Path[0].Site
	}
	if len(got.Operations) != 2 || len(sites) != 2 {
		t.Fatalf("%s: want one restock and one prices query: %+v", got.Entry, got.Operations)
	}
	return sites
}
