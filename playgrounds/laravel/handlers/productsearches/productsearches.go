package productsearches

import (
	"log/slog"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// Show finds the products whose name contains the term.
func Show(r *web.Request) *web.Response {
	term := r.PathValue("term")

	names, err := model.Query[models.Product]().
		WhereLike("name", "%"+term+"%", false).
		OrderBy("name").
		Pluck[string](r, "name")
	if err != nil {
		return web.Fail(err)
	}
	slog.InfoContext(r, "searched the products", "term", term, "results", len(names))

	return web.JSON(map[string]any{"term": term, "products": names})
}
