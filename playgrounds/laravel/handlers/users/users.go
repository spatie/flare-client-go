package users

import (
	"fmt"
	"strings"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// Index lists the names of the users, with one query.
func Index(r *web.Request) *web.Response {
	names, err := model.Query[models.User]().OrderBy("id").Pluck[string](r, "name")
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(strings.Join(names, ", "))
}

// Show reads the user with a query that binds the id from the route.
func Show(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(fmt.Sprintf("%s <%s>", user.Name, user.Email))
}
