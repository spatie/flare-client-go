package jobs

import (
	"context"
	"fmt"
	"log/slog"
)

// SendConfirmation fails for orders with an odd number.
type SendConfirmation struct {
	Order int
}

func (j SendConfirmation) Handle(ctx context.Context) error {
	if j.Order%2 == 1 {
		return fmt.Errorf("sending the confirmation of order %d: the mail server is down", j.Order)
	}
	slog.InfoContext(ctx, "confirmation sent", "order", j.Order)

	return nil
}
