package commands

import (
	"context"
	"log/slog"

	"go.laravel.com/console"
)

// Import imports the orders.
type Import struct{}

func (*Import) Name() string        { return "import" }
func (*Import) Description() string { return "Import the orders" }

func (*Import) Run(ctx context.Context, c *console.Console) error {
	slog.InfoContext(ctx, "imported the orders", "rows", 3)
	c.Info("Imported the orders")

	return nil
}
