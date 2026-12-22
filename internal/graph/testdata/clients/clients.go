package clients

import (
	"context"
	"net/http"

	"github.com/jaguellz/slopcheck/internal/graph/testdata/clients/redis"
)

type Catalog interface{ List(context.Context) }

func Refresh(ctx context.Context, catalog Catalog, cache *redis.Client, client *http.Client, request *http.Request) {
	catalog.List(ctx)
	cache.MGet(ctx, "stock")
	client.Do(request)
}
