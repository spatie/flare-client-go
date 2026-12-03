package dashboard

import (
	"context"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/model"
	"go.laravel.com/task"
	"go.laravel.com/web"

	"app/models"
)

// Show runs four queries at the same time, reads the best selling products
// from the cache, and reads the customer of each latest order one by one.
func Show(r *web.Request) *web.Response {
	var (
		revenue                     int64
		orders, customers, lowStock int
	)
	err := task.Run(r,
		func(ctx context.Context) (err error) {
			revenue, err = model.Query[models.Order]().Sum[int64](ctx, "total")
			return err
		},
		func(ctx context.Context) (err error) {
			orders, err = model.Query[models.Order]().Count(ctx)
			return err
		},
		func(ctx context.Context) (err error) {
			customers, err = model.Query[models.User]().Count(ctx)
			return err
		},
		func(ctx context.Context) (err error) {
			lowStock, err = model.Query[models.Product]().WhereLt("stock", 10).Count(ctx)
			return err
		},
	)
	if err != nil {
		return web.Fail(err)
	}

	topProducts, err := cache.Remember(r, models.TopSellingCacheKey, time.Minute, models.TopSellingProducts)
	if err != nil {
		return web.Fail(err)
	}

	latestOrders, err := model.Query[models.Order]().OrderByDesc("id").Limit(10).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	// On purpose: model.LoadMany reads every customer with one query...
	for i := range latestOrders {
		if err := model.Load(r, &latestOrders[i], "user"); err != nil {
			return web.Fail(err)
		}
	}

	return web.JSON(map[string]any{
		"revenue":       revenue,
		"orders":        orders,
		"customers":     customers,
		"low_stock":     lowStock,
		"top_products":  topProducts,
		"latest_orders": latestOrders,
	})
}
