package commands

import (
	"context"
	"fmt"

	"go.laravel.com/console"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/jobs"
	"app/models"
)

// SendNewsletter dispatches the newsletter job for each customer at once.
type SendNewsletter struct{}

func (*SendNewsletter) Name() string        { return "shop:send-newsletter" }
func (*SendNewsletter) Description() string { return "Send the newsletter to each customer" }

func (*SendNewsletter) Run(ctx context.Context, c *console.Console) error {
	customers, err := model.Query[models.User]().Get(ctx)
	if err != nil {
		return err
	}

	newsletters := make([]jobs.SendNewsletter, len(customers))
	for i, customer := range customers {
		newsletters[i] = jobs.SendNewsletter{Customer: customer}
	}
	ids, err := queue.Bulk(ctx, newsletters)
	if err != nil {
		return err
	}
	c.Info(fmt.Sprintf("Dispatched the newsletter for %d customers", len(ids)))

	return nil
}
