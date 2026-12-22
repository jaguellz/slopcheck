package warehouse

import "context"

type Service struct{ db Database }
type Database interface {
	Selectx(context.Context, *[]int, Query, string) error
}

type Query struct{ table string }

func Select(string) Query { return Query{} }
func (q Query) From(table string) Query {
	q.table = table
	return q
}

const stock = "inventory"

func (s Service) Fetch(ctx context.Context) {
	_ = Select("id").From("discarded")
	query := Select("id").From(stock)
	var ids []int
	s.db.Selectx(ctx, &ids, query, "lookup")
}
