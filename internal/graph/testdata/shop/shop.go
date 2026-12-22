package shop

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jaguellz/slopcheck/internal/graph/testdata/shop/warehouse"
)

type Service struct{ warehouse.Service }

func (s Service) Fetch(ctx context.Context) {
	s.local(ctx)
	s.regional(ctx)
	fmt.Println("fetched")
}

func (s Service) local(ctx context.Context)    { s.Service.Fetch(ctx) }
func (s Service) regional(ctx context.Context) { s.Service.Fetch(ctx) }

func Catalog(db *sql.DB) {
	db.QueryRow("SELECT EXTRACT(YEAR FROM created_at) FROM products")
	db.QueryRow(`SELECT 'from fake', "from alias" FROM shop."categories"`)
	db.Exec("INSERT INTO orders(id) VALUES (1)")
	db.Exec("UPDATE inventory SET available = true")
	db.Exec("DELETE FROM drafts")
}

func ProductChanges(db *sql.DB) {
	db.QueryRow("SELECT a IS DISTINCT FROM b AS changed FROM products")
	db.QueryRow("SELECT a IS NOT DISTINCT FROM b AS unchanged FROM products")
	db.QueryRow("SELECT $$from fake text$$ FROM products")
}
