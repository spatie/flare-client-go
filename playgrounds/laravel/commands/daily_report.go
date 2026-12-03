package commands

import (
	"context"
	"errors"
	"log/slog"

	"go.laravel.com/console"
)

// DailyReport always fails.
type DailyReport struct{}

func (*DailyReport) Name() string        { return "shop:daily-report" }
func (*DailyReport) Description() string { return "Builds the daily report, and fails" }

func (*DailyReport) Run(ctx context.Context, c *console.Console) error {
	slog.InfoContext(ctx, "building the daily report")

	return errors.New("the report storage is full")
}
