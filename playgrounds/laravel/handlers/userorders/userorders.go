package userorders

import (
	"fmt"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// Index lists the totals of the orders of a user, with two queries in one request.
func Index(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	totals, err := model.Related[models.Order](&user, "orders").OrderBy("id").Pluck[int64](r, "total")
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(fmt.Sprintf("%s has %d orders: %v", user.Name, len(totals), totals))
}
