package customerhistories

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/log"
	"go.laravel.com/model"
	"go.laravel.com/task"
	"go.laravel.com/web"

	"app/models"
)

// Show shows the orders of a customer, with one query for the orders, and
// two queries for the items and the products of each order.
func Show(r *web.Request) *web.Response {
	customer, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	r = r.WithContext(log.With(r, "customer", customer.ID))

	orders, err := model.Related[models.Order](&customer, "orders").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	var spent int64
	for i := range orders {
		if err := model.Load(r, &orders[i], "items.product"); err != nil {
			return web.Fail(err)
		}
		spent += orders[i].Total
	}

	// The loyalty tier comes from a slow service, so the cache keeps it for five minutes...
	tier, err := cache.Remember(r, fmt.Sprintf("shop:tier:%d", customer.ID), 5*time.Minute,
		func(ctx context.Context) (string, error) {
			if err := task.Sleep(ctx, 25*time.Millisecond); err != nil {
				return "", err
			}
			if spent > 50_000 {
				return "gold", nil
			}

			return "silver", nil
		})
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"customer": customer.Name,
		"tier":     tier,
		"spent":    spent,
		"orders":   orders,
	})
}
