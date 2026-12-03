package orders

import (
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// Show shows an order with its customer and its items. Each item then reads
// its product on its own.
func Show(r *web.Request) *web.Response {
	order, err := model.FromRoute[models.Order](r, "order")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Load(r, &order, "user", "items"); err != nil {
		return web.Fail(err)
	}
	// On purpose: loading "items.product" reads every product with one query...
	for i := range order.Items {
		if err := model.Load(r, &order.Items[i], "product"); err != nil {
			return web.Fail(err)
		}
	}

	return web.JSON(order)
}
