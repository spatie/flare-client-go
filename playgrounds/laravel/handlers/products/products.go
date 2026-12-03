package products

import (
	"context"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// Index lists the products. The cache keeps the list for 30 seconds.
func Index(r *web.Request) *web.Response {
	products, err := cache.Remember(r, models.ProductListCacheKey, 30*time.Second,
		func(ctx context.Context) ([]models.Product, error) {
			return model.Query[models.Product]().OrderBy("name").Get(ctx)
		})
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(products)
}
