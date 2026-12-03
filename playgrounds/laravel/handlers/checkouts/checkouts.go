package checkouts

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/log"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/jobs"
	"app/models"
)

// Checkout is the customer and the products in the cart.
type Checkout struct {
	Customer int64      `json:"customer"`
	Items    []CartItem `json:"items"`
}

func (f *Checkout) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Customer, rule.Required, model.Exists[models.User]()),
		rule.Field(&f.Items, rule.Bail, rule.Required, rule.Max(10)),
	)
}

type CartItem struct {
	Product  int64 `json:"product"`
	Quantity int64 `json:"quantity"`
}

func (i *CartItem) Rules() validation.Rules {
	return validation.For(i,
		rule.Field(&i.Product, rule.Required, model.Exists[models.Product]()),
		rule.Field(&i.Quantity, rule.Required, rule.Min(1)),
	)
}

type line struct {
	product  models.Product
	quantity int64
}

// Store places an order, like the checkout of a real shop: it checks the
// stock, charges the card with an outgoing HTTP request, stores the order in
// one transaction, dispatches two jobs and clears a cache in the background.
//
// A declined card gives a 402. When the payment provider is down, the
// checkout fails with a server error, which Flare reports.
func Store(r *web.Request) *web.Response {
	checkout, err := r.Validate[Checkout]()
	if err != nil {
		return web.Fail(err)
	}

	customer, err := model.Find[models.User](r, checkout.Customer)
	if err != nil {
		return web.Fail(err)
	}
	r = r.WithContext(log.With(r, "customer", customer.ID))

	lines, err := productsInStock(r, checkout.Items)
	if err != nil {
		return web.Fail(err)
	}
	var total int64
	for _, line := range lines {
		total += line.product.Price * line.quantity
	}

	charge, err := chargeCard(r, &customer, total)
	if err != nil {
		return web.Fail(err)
	}

	order := models.Order{UserID: customer.ID, Total: total}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Create(ctx, &order); err != nil {
			return err
		}
		for i := range lines {
			item := models.OrderItem{
				ProductID: lines[i].product.ID,
				Quantity:  lines[i].quantity,
				Price:     lines[i].product.Price,
			}
			if err := model.CreateRelated(ctx, &order, "items", &item); err != nil {
				return err
			}
			if err := model.Decrement(ctx, &lines[i].product, "stock", lines[i].quantity); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return web.Fail(err)
	}

	if _, err := queue.Dispatch(r, jobs.SendOrderConfirmation{Order: order}); err != nil {
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, jobs.RefreshTopProducts{}); err != nil {
		return web.Fail(err)
	}
	r.Background(func(ctx context.Context) error {
		if err := cache.Forget(ctx, models.ProductListCacheKey); err != nil {
			return err
		}
		slog.InfoContext(ctx, "cleared the cached product list")

		return nil
	})
	slog.InfoContext(r, "placed an order",
		"order", order.ID, "customer", customer.ID, "total", total, "items", len(lines))

	return web.JSON(map[string]any{"order": order.ID, "total": order.Total, "charge": charge})
}

// productsInStock returns the product of each item in the cart. It fails
// with a validation error for each item that asks for more than the stock.
func productsInStock(r *web.Request, items []CartItem) ([]line, error) {
	ids := make([]int64, len(items))
	for i, item := range items {
		ids[i] = item.Product
	}
	products, err := model.FindMany[models.Product](r, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]models.Product, len(products))
	for _, product := range products {
		byID[product.ID] = product
	}

	invalid := &web.InputError{}
	lines := make([]line, 0, len(items))
	for i, item := range items {
		product, ok := byID[item.Product]
		if !ok {
			return nil, web.Errorf(http.StatusUnprocessableEntity, "Product %d does not exist.", item.Product)
		}
		if product.Stock < item.Quantity {
			slog.WarnContext(r, "not enough stock",
				"product", product.ID, "stock", product.Stock, "wanted", item.Quantity)
			invalid.Fields.Add(fmt.Sprintf("items.%d.quantity", i), fmt.Sprintf("Only %d are left in stock.", product.Stock))
		}
		lines = append(lines, line{product: product, quantity: item.Quantity})
	}
	if len(invalid.Fields) > 0 {
		return nil, invalid
	}

	return lines, nil
}

// chargeCard charges the card of the customer at the payment provider, and
// returns the id of the charge.
func chargeCard(r *web.Request, customer *models.User, amount int64) (string, error) {
	type charged struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}

	charge, err := httpclient.JSON(map[string]int64{"amount": amount, "customer": customer.ID}).
		PostJSON[charged](r, urls.To(r, "/api/payments/charges"))
	if err != nil {
		return "", err
	}
	if charge.Status == "declined" {
		slog.WarnContext(r, "the card was declined", "customer", customer.ID, "amount", amount)

		return "", web.Errorf(http.StatusPaymentRequired, "the card was declined")
	}

	return charge.ID, nil
}
