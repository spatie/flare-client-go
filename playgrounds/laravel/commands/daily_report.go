package commands

import (
	"context"
	"fmt"
	"log/slog"

	"go.laravel.com/console"
	"go.laravel.com/model"

	"app/models"
)

// DailyReport builds the daily sales report, with one query for the items of
// each product. The schedule runs it every minute.
type DailyReport struct{}

func (*DailyReport) Name() string        { return "shop:daily-report" }
func (*DailyReport) Description() string { return "Build the daily sales report" }

func (*DailyReport) Run(ctx context.Context, c *console.Console) error {
	products, err := model.Query[models.Product]().OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}

	var revenue int64
	for i := range products {
		items, err := model.Related[models.OrderItem](&products[i], "order_items").Get(ctx)
		if err != nil {
			return err
		}
		for _, item := range items {
			revenue += item.Subtotal()
		}
	}
	slog.InfoContext(ctx, "built the daily sales report", "products", len(products), "revenue", revenue)
	c.Info(fmt.Sprintf("The shop sold %d cents of %d products", revenue, len(products)))

	return nil
}
