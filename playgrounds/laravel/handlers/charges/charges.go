// Package charges is a fake payment provider. The checkout calls it with an
// outgoing HTTP request, as a real shop calls Stripe.
package charges

import (
	"fmt"
	"net/http"
	"time"

	"go.laravel.com/task"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// NewCharge is a charge of a card, with the amount in cents.
type NewCharge struct {
	Amount   int64 `json:"amount"`
	Customer int64 `json:"customer"`
}

func (f *NewCharge) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Amount, rule.Required, rule.Min(1)),
		rule.Field(&f.Customer, rule.Required),
	)
}

// Store charges a card. The provider declines one in eleven charges, and is
// down for one in seventeen charges.
func Store(r *web.Request) *web.Response {
	charge, err := r.Validate[NewCharge]()
	if err != nil {
		return web.Fail(err)
	}

	if err := task.Sleep(r, time.Duration(30+charge.Amount%61)*time.Millisecond); err != nil {
		return web.Fail(err)
	}

	if charge.Amount%17 == 0 {
		return web.JSON(map[string]string{"error": "the payment provider is down"}).
			WithStatus(http.StatusServiceUnavailable)
	}
	status := "succeeded"
	if charge.Amount%11 == 0 {
		status = "declined"
	}

	return web.JSON(map[string]string{
		"id":     fmt.Sprintf("ch_%d_%d", charge.Customer, charge.Amount),
		"status": status,
	})
}
