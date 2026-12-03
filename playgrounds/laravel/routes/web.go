package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/demo"
	"app/handlers/welcome"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)

	route.Get("/error", demo.Fail)
	route.Get("/report", demo.Report)
	route.Get("/panic", demo.Panic)
	route.Get("/log", demo.Log)
	route.Get("/job", demo.Job)
	route.Get("/users/{user}", demo.User)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
