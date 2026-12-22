package shop

import (
	"context"
	"database/sql"
	"sync"

	"github.com/jaguellz/slopcheck/internal/graph/testdata/shop/warehouse"
)

type Loader interface{ Load() }
type AggregatorOptions struct{ Stock, Prices, Restock, Discounts *bool }
type loaders struct {
	Stock     *stockLoader
	Prices    *pricesLoader
	Restock   *restockLoader
	Discounts *discountsLoader
}

func Filter(options *AggregatorOptions, all loaders) loaders {
	var selected loaders
	if options.Stock != nil {
		selected.Stock = all.Stock
	}
	if options.Prices != nil {
		selected.Prices = all.Prices
	}
	if options.Restock != nil {
		selected.Restock = all.Restock
	}
	if options.Discounts != nil {
		selected.Discounts = all.Discounts
	}
	return selected
}

type future struct{ compute func() }

func NewLazyFuture(compute func()) future { return future{sync.OnceFunc(compute)} }
func (f future) GetResult()               { f.compute() }

type stockLoader struct {
	prices  *pricesLoader
	db      warehouse.Database
	pending future
}

func newStock(db warehouse.Database, prices *pricesLoader) *stockLoader {
	l := &stockLoader{db: db, prices: prices}
	l.pending = NewLazyFuture(l.fetch)
	_ = NewLazyFuture(func() { l.pending = NewLazyFuture(prices.Load) })
	return l
}

func (l *stockLoader) Needs() []Loader { return []Loader{l.prices} }
func (l *stockLoader) Load()           { l.GetResult() }
func (l *stockLoader) GetResult()      { l.pending.GetResult() }
func (l *stockLoader) fetch() {
	var ids []int
	query := warehouse.Select("id").From("stock_levels")
	l.db.Selectx(context.Background(), &ids, query, "stock")
}

type pricesLoader struct{ db warehouse.Database }

func (l *pricesLoader) Load() {
	other := newStock(l.db, l)
	_ = NewLazyFuture(other.GetResult)
	_ = NewLazyFuture(func() {
		var backup []int
		query := warehouse.Select("id").From("unused_backup")
		l.db.Selectx(context.Background(), &backup, query, "backup")
	})
	var ids []int
	query := warehouse.Select("id").From("prices")
	l.db.Selectx(context.Background(), &ids, query, "prices")
}

type restockLoader struct{ stock *stockLoader }

func (l *restockLoader) Load() {
	pending := NewLazyFuture(l.stock.GetResult)
	pending.GetResult()
}

type discountsLoader struct{ a Aggregator }

func (l *discountsLoader) Load() {
	_ = NewLazyFuture(func() {
		l.a.AggregateItems(&AggregatorOptions{Stock: new(bool)})
	})
	pending := NewLazyFuture(func() {
		var count int
		l.a.catalog.QueryRow("SELECT count(*) FROM discounts").Scan(&count)
	})
	pending.GetResult()
}

type Aggregator struct {
	db       warehouse.Database
	catalog  *sql.DB
	schedule func(loaders)
}

func (a Aggregator) AggregateItems(options *AggregatorOptions) {
	prices := &pricesLoader{a.db}
	stock := newStock(a.db, prices)
	all := loaders{Stock: stock, Prices: prices, Restock: &restockLoader{stock}, Discounts: &discountsLoader{a}}
	a.schedule(Filter(options, all))
}

func Stock(a Aggregator) {
	a.AggregateItems(&AggregatorOptions{Stock: new(bool)})
}

func Prices(a Aggregator) {
	a.AggregateItems(&AggregatorOptions{Prices: new(bool)})
}

func Both(a Aggregator) {
	a.AggregateItems(&AggregatorOptions{Stock: new(bool), Prices: new(bool)})
}

func Restock(a Aggregator) {
	a.AggregateItems(&AggregatorOptions{Restock: new(bool)})
}

func StockAndRestock(a Aggregator) {
	a.AggregateItems(&AggregatorOptions{Stock: new(bool), Restock: new(bool)})
}

func Twice(a Aggregator) {
	a.AggregateItems(&AggregatorOptions{Stock: new(bool), Prices: new(bool)})
	a.AggregateItems(&AggregatorOptions{Stock: new(bool), Prices: new(bool)})
}

func Discounts(a Aggregator) {
	_ = NewLazyFuture(func() {
		a.AggregateItems(&AggregatorOptions{Prices: new(bool)})
	})
	a.AggregateItems(&AggregatorOptions{Discounts: new(bool)})
}

func DeclaredOptions(a Aggregator) {
	var opts = &AggregatorOptions{Prices: new(bool)}
	{
		var opts = &AggregatorOptions{Stock: new(bool)}
		_ = opts
	}
	a.AggregateItems(opts)
}

func ReplaceOptions(a Aggregator) {
	opts := &AggregatorOptions{Restock: new(bool)}
	a.AggregateItems(opts)
	opts = &AggregatorOptions{Stock: new(bool), Prices: new(bool)}
	opts.Stock = nil
	a.AggregateItems(opts)
}

func ConditionalOptions(a Aggregator, restock bool) {
	opts := &AggregatorOptions{Prices: new(bool)}
	if restock {
		opts = &AggregatorOptions{Restock: new(bool)}
	}
	a.AggregateItems(opts)
}

func CurrentOffers(db *sql.DB) {
	_ = NewLazyFuture(func() {
		db.QueryRow("SELECT count(*) FROM archived_offers")
	})
	pending := NewLazyFuture(func() {
		db.QueryRow("SELECT count(*) FROM offers")
	})
	pending.GetResult()
}

func (l *restockLoader) Needs() []Loader {
	_ = NewLazyFuture(func() { _ = []Loader{l.stock.prices} })
	return nil
}

func ClearInSibling(a Aggregator, skip bool) {
	opts := &AggregatorOptions{Prices: new(bool)}
	if skip {
		opts.Prices = nil
	} else {
		a.AggregateItems(opts)
	}
}

func ReplaceInSibling(a Aggregator, skip bool) {
	opts := &AggregatorOptions{Prices: new(bool)}
	if skip {
		opts = &AggregatorOptions{Restock: new(bool)}
	} else {
		a.AggregateItems(opts)
	}
}

func OfferSources(db *sql.DB, regional bool) {
	p := NewLazyFuture(func() { db.QueryRow("SELECT id FROM expired") })
	p = NewLazyFuture(func() { db.QueryRow("SELECT id FROM offers") })
	p.GetResult()

	first, second := NewLazyFuture(func() { db.QueryRow("SELECT id FROM ignored") }),
		NewLazyFuture(func() { db.QueryRow("SELECT id FROM coupons") })
	_ = first
	second.GetResult()

	local := NewLazyFuture(func() { db.QueryRow("SELECT id FROM local_offers") })
	alias := local
	local = NewLazyFuture(func() { db.QueryRow("SELECT id FROM superseded") })
	if regional {
		alias = NewLazyFuture(func() { db.QueryRow("SELECT id FROM regional_offers") })
	}
	alias.GetResult()

	unused := NewLazyFuture(func() { db.QueryRow("SELECT id FROM archived") })
	_ = func() { unused.GetResult() }
}

type offersLoader struct {
	db       *sql.DB
	regional bool
}

func (l *offersLoader) Load() {
	p := NewLazyFuture(func() { l.db.QueryRow("SELECT id FROM expired") })
	p = NewLazyFuture(func() { l.db.QueryRow("SELECT id FROM offers") })
	p.GetResult()

	var first, second = NewLazyFuture(func() { l.db.QueryRow("SELECT id FROM ignored") }),
		NewLazyFuture(func() { l.db.QueryRow("SELECT id FROM coupons") })
	_ = first
	second.GetResult()

	local := NewLazyFuture(func() { l.db.QueryRow("SELECT id FROM local_offers") })
	alias := local
	local = NewLazyFuture(func() { l.db.QueryRow("SELECT id FROM superseded") })
	if l.regional {
		alias = NewLazyFuture(func() { l.db.QueryRow("SELECT id FROM regional_offers") })
	}
	alias.GetResult()
}

func ClosureOptions(a Aggregator) {
	opts := &AggregatorOptions{}
	func() { opts.Prices = new(bool) }()
	_ = func() { opts.Stock = new(bool) }
	a.AggregateItems(opts)
}

func FutureOrder(db *sql.DB) {
	p := NewLazyFuture(func() { db.QueryRow("SELECT id FROM before_assignment") })
	p = func() future {
		p.GetResult()
		return future{}
	}()

	captured := NewLazyFuture(func() { db.QueryRow("SELECT id FROM captured_receiver") })
	captured = NewLazyFuture(captured.GetResult)
	captured.GetResult()

	current := NewLazyFuture(func() { db.QueryRow("SELECT id FROM before_reset") })
	reset := NewLazyFuture(func() { current = future{} })
	current.GetResult()
	reset.GetResult()
}

func ChangeAfterAggregation(a Aggregator) {
	opts := &AggregatorOptions{Prices: new(bool)}
	change := NewLazyFuture(func() { opts.Stock = new(bool) })
	a.AggregateItems(opts)
	change.GetResult()
}

func DeferredChange(a Aggregator) {
	opts := &AggregatorOptions{Prices: new(bool)}
	defer func() { opts.Stock = new(bool) }()
	a.AggregateItems(opts)
}

func ChangeBeforeAggregation(a Aggregator) {
	opts := &AggregatorOptions{Prices: new(bool)}
	change := NewLazyFuture(func() { opts.Stock = new(bool) })
	change.GetResult()
	a.AggregateItems(opts)
}

func ChangeThenAggregate(a Aggregator) {
	opts := &AggregatorOptions{Prices: new(bool)}
	change := NewLazyFuture(func() { opts.Stock = new(bool) })
	aggregate := NewLazyFuture(func() { a.AggregateItems(opts) })
	change.GetResult()
	aggregate.GetResult()
}

func AggregateThenChange(a Aggregator) {
	opts := &AggregatorOptions{Prices: new(bool)}
	change := NewLazyFuture(func() { opts.Stock = new(bool) })
	aggregate := NewLazyFuture(func() { a.AggregateItems(opts) })
	aggregate.GetResult()
	change.GetResult()
}

func DeferredAggregate(a Aggregator) {
	opts := &AggregatorOptions{Prices: new(bool)}
	agg := NewLazyFuture(func() { a.AggregateItems(opts) })
	opts.Prices = nil
	defer agg.GetResult()
	opts.Prices = new(bool)
}

func ForwardedAggregate(a Aggregator) {
	opts := &AggregatorOptions{Prices: new(bool)}
	agg := NewLazyFuture(func() { a.AggregateItems(opts) })
	opts.Prices = nil
	wrapper := NewLazyFuture(agg.GetResult)
	opts.Prices = new(bool)
	wrapper.GetResult()
}

func DeferredFutureChange(a Aggregator) {
	opts := &AggregatorOptions{Prices: new(bool)}
	change := NewLazyFuture(func() { opts.Stock = new(bool) })
	defer change.GetResult()
	a.AggregateItems(opts)
}

func NestedForwardedAggregate(a Aggregator) {
	opts := &AggregatorOptions{Prices: new(bool)}
	agg := NewLazyFuture(func() { a.AggregateItems(opts) })
	wrapper := NewLazyFuture(NewLazyFuture(agg.GetResult).GetResult)
	wrapper.GetResult()
}
