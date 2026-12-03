package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/charges"
	"app/handlers/checkouts"
	"app/handlers/customerhistories"
	"app/handlers/dashboard"
	"app/handlers/orders"
	"app/handlers/products"
	"app/handlers/productsearches"
	"app/handlers/queuedjobs"
	"app/handlers/salesreports"
	"app/handlers/unpaidinvoices"
	"app/handlers/userorders"
	"app/handlers/users"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)

	route.Get("/users", users.Index)
	route.Get("/users/{user}", users.Show)
	route.Get("/users/{user}/orders", userorders.Index)
	route.Get("/query-error", unpaidinvoices.Index)

	route.Get("/shop/dashboard", dashboard.Show)
	route.Get("/shop/products", products.Index)
	route.Get("/shop/search/{term}", productsearches.Show)
	route.Get("/shop/orders/{order}", orders.Show)
	route.Get("/shop/customers/{user}/history", customerhistories.Show)
	route.Get("/shop/reports/sales", salesreports.Show)
	route.Post("/shop/checkout", checkouts.Store)

	route.Post("/payments/charges", charges.Store)

	route.Get("/queue/job", queuedjobs.Job)
	route.Get("/queue/failing", queuedjobs.Failing)
	route.Get("/queue/delayed", queuedjobs.Delayed)
	route.Get("/queue/chain", queuedjobs.Chain)
	route.Get("/queue/batch", queuedjobs.Batch)
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
