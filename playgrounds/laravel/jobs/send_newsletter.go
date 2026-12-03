package jobs

import (
	"context"
	"log/slog"
	"time"

	"go.laravel.com/task"

	"app/models"
)

// SendNewsletter sends the newsletter to one customer.
type SendNewsletter struct {
	Customer models.User `queue:"model"`
}

func (j SendNewsletter) Handle(ctx context.Context) error {
	if err := task.Sleep(ctx, 20*time.Millisecond); err != nil {
		return err
	}
	slog.InfoContext(ctx, "sent the newsletter", "customer", j.Customer.ID, "name", j.Customer.Name)

	return nil
}
