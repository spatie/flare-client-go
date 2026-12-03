package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/diagnostics"
	"app/handlers/sessions"
	"app/handlers/welcome"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)

	route.Get("/error", diagnostics.Error)
	route.Get("/report", diagnostics.Report)
	route.Get("/panic", diagnostics.Panic)
	route.Get("/log", diagnostics.Log)
	route.Get("/login/{user}", sessions.Store)
	route.Get("/logout", sessions.Destroy)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
