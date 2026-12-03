package jobs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/task"

	"app/models"
)

// SyncInventory sends the stock of the shop to the warehouse. The warehouse
// never answers, so the job fails three times, a second apart.
type SyncInventory struct{}

func (SyncInventory) JobOptions() queue.Options {
	return queue.Options{Tries: 3, Backoff: []time.Duration{time.Second}}
}

func (SyncInventory) Handle(ctx context.Context) error {
	products, err := model.Query[models.Product]().Count(ctx)
	if err != nil {
		return err
	}
	if err := task.Sleep(ctx, 100*time.Millisecond); err != nil {
		return err
	}
	slog.WarnContext(ctx, "the warehouse did not answer", "products", products)

	return errors.New("the warehouse API timed out")
}
