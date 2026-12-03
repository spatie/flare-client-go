package salesreports

import (
	"log/slog"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/task"
	"go.laravel.com/web"

	"app/models"
)

// Show builds the sales report: one query for the items of each product,
// about 30 queries, and then a slow render step.
func Show(r *web.Request) *web.Response {
	products, err := model.Query[models.Product]().OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	lines := make([]map[string]any, 0, len(products))
	// On purpose: WithSum on the product query sums the items in the same query...
	for i := range products {
		items, err := model.Related[models.OrderItem](&products[i], "order_items").Get(r)
		if err != nil {
			return web.Fail(err)
		}

		var sold, revenue int64
		for _, item := range items {
			sold += item.Quantity
			revenue += item.Subtotal()
		}
		lines = append(lines, map[string]any{"product": products[i].Name, "sold": sold, "revenue": revenue})
	}

	// Rendering the report as a PDF takes a while...
	if err := task.Sleep(r, 150*time.Millisecond); err != nil {
		return web.Fail(err)
	}
	slog.WarnContext(r, "the sales report is slow, move the report to a queued job", "products", len(lines))

	return web.JSON(map[string]any{"products": lines})
}
