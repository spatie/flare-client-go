package jobs

import (
	"context"
	"log/slog"
	"time"

	"go.laravel.com/cache"

	"app/models"
)

// RefreshTopProducts reads the best selling products again, and stores them in the cache.
type RefreshTopProducts struct{}

func (RefreshTopProducts) Handle(ctx context.Context) error {
	products, err := models.TopSellingProducts(ctx)
	if err != nil {
		return err
	}
	if err := cache.Put(ctx, models.TopSellingCacheKey, products, time.Minute); err != nil {
		return err
	}
	slog.InfoContext(ctx, "refreshed the top products", "products", len(products))

	return nil
}
