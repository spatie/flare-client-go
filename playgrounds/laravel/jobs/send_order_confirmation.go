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

// SendOrderConfirmation sends the confirmation mail of an order. The mail
// server refuses every seventh order, so the job fails, tries again after
// two seconds, and fails for good.
type SendOrderConfirmation struct {
	Order models.Order `queue:"model"`
}

func (SendOrderConfirmation) JobOptions() queue.Options {
	return queue.Options{Tries: 2, Backoff: []time.Duration{2 * time.Second}}
}

func (j SendOrderConfirmation) Handle(ctx context.Context) error {
	order := j.Order
	if err := model.Load(ctx, &order, "user", "items.product"); err != nil {
		return err
	}

	if err := task.Sleep(ctx, 40*time.Millisecond); err != nil {
		return err
	}
	if order.ID%7 == 0 {
		return errors.New("the mail server refused the connection")
	}
	slog.InfoContext(ctx, "sent the order confirmation",
		"order", order.ID, "customer", order.User.Name, "total", order.Total, "items", len(order.Items))

	return nil
}
