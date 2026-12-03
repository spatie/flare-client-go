// A small Laravel Go app to try the Flare client by hand. Each route tries
// one feature.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/queue"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	flare "github.com/spatie/flare-client-go"
	"github.com/spatie/flare-client-go/flarelaravel"
)

func main() {
	laravel.Run(flarelaravel.Install(laravel.Options{
		Routes:   laravel.Routes{Web: routes},
		Jobs:     []any{SendConfirmation{}},
		Commands: []laravel.Command{DailyReport{}},
	},
		flare.WithTraceSampleRate(1),
		flare.WithErrorHandler(func(err error) { fmt.Fprintln(os.Stderr, err) }),
	))
}

func routes(route *routing.Router, _ *config.Config) {
	route.Get("/", func(*web.Request) *web.Response {
		return web.Text("Try /error, /report, /panic, /log, /job and /users/7")
	})

	// A returned error is an unhandled error in Flare.
	route.Get("/error", func(*web.Request) *web.Response {
		return web.Fail(fmt.Errorf("charging the card: %w", errors.New("the payment provider is down")))
	})

	// A reported error does not fail the request.
	route.Get("/report", func(r *web.Request) *web.Response {
		r.Report(errors.New("the newsletter service is slow"))

		return web.Text("reported an error")
	})

	route.Get("/panic", func(*web.Request) *web.Response {
		var order *struct{ total int }

		return web.Text(fmt.Sprint(order.total))
	})

	// Flare links these log records to the trace of the request.
	route.Get("/log", func(r *web.Request) *web.Response {
		slog.InfoContext(r, "order placed", "order", 1234, "total", 59.90)
		slog.WarnContext(r, "stock is low", "product", "desk lamp")

		return web.Text("logged two records")
	})

	// Dispatches a job that fails for odd orders.
	route.Get("/job", func(r *web.Request) *web.Response {
		order := int(time.Now().Unix() % 100)
		if _, err := queue.Dispatch(r, SendConfirmation{Order: order}); err != nil {
			return web.Fail(err)
		}

		return web.Text(fmt.Sprintf("dispatched a job for order %d", order))
	})

	route.Get("/users/{user}", func(r *web.Request) *web.Response {
		return web.Text("user " + r.PathValue("user"))
	})
}

// SendConfirmation is a queued job. It fails for orders with an odd number.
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

// DailyReport is a command that fails: go run . shop:daily-report
type DailyReport struct{}

func (DailyReport) Name() string { return "shop:daily-report" }

func (DailyReport) Description() string { return "Builds the daily report, and fails" }

func (DailyReport) Run(ctx context.Context, _ *console.Console) error {
	slog.InfoContext(ctx, "building the daily report")

	return errors.New("the report storage is full")
}
