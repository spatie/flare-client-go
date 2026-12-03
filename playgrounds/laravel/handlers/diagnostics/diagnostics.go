// Package diagnostics tries one feature of the Flare client in each handler.
package diagnostics

import (
	"errors"
	"log/slog"

	"go.laravel.com/web"
)

// Error fails the request with an error, which gives a 500 status.
func Error(*web.Request) *web.Response {
	return web.Fail(errors.New("the refund gateway timed out"))
}

// Report reports an error that the app handles itself.
func Report(r *web.Request) *web.Response {
	r.Report(errors.New("the disk is full"))

	return web.Text("Reported an error, and carried on")
}

func Log(r *web.Request) *web.Response {
	slog.InfoContext(r, "the user logged in", "user", 42)
	slog.WarnContext(r, "the cache is almost full")

	return web.Text("Logged two lines")
}

func Panic(*web.Request) *web.Response {
	panic("the card reader broke")
}
