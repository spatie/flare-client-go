package unpaidinvoices

import (
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// Index fails, because the invoices table does not exist.
func Index(r *web.Request) *web.Response {
	invoices, err := model.Query[models.Invoice]().WhereEq("paid", false).Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(invoices)
}
