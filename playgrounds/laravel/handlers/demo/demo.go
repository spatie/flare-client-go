// Package demo holds one handler for each Flare feature to try.
package demo

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/jobs"
)

// Fail returns an error. Flare shows it as an unhandled error.
func Fail(*web.Request) *web.Response {
	return web.Fail(fmt.Errorf("charging the card: %w", errors.New("the payment provider is down")))
}

// Report reports an error without failing the request.
func Report(r *web.Request) *web.Response {
	r.Report(errors.New("the newsletter service is slow"))

	return web.Text("reported an error")
}

func Panic(*web.Request) *web.Response {
	var order *struct{ total int }

	return web.Text(fmt.Sprint(order.total))
}

// Log writes records that Flare links to the trace of the request.
func Log(r *web.Request) *web.Response {
	slog.InfoContext(r, "order placed", "order", 1234, "total", 59.90)
	slog.WarnContext(r, "stock is low", "product", "desk lamp")

	return web.Text("logged two records")
}

// Job dispatches a job that fails for odd orders.
func Job(r *web.Request) *web.Response {
	order := int(time.Now().Unix() % 100)
	if _, err := queue.Dispatch(r, jobs.SendConfirmation{Order: order}); err != nil {
		return web.Fail(err)
	}

	return web.Text(fmt.Sprintf("dispatched a job for order %d", order))
}

func User(r *web.Request) *web.Response {
	return web.Text("user " + r.PathValue("user"))
}
