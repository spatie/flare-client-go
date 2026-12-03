package factories

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/model"

	"app/models"
)

var Order = factory.New(func(*factory.Faker) models.Order {
	return models.Order{}
}).For("user", User)

// TotaledOrder sets the total of each order to the sum of its items.
var TotaledOrder = Order.AfterCreating(func(ctx context.Context, order *models.Order) error {
	var total int64
	for _, item := range order.Items {
		total += item.Subtotal()
	}

	return model.Update(ctx, order, db.Values{"total": total})
})

var OrderItem = factory.New(func(fake *factory.Faker) models.OrderItem {
	return models.OrderItem{
		Quantity: int64(fake.Number(1, 3)),
		Price:    int64(fake.Number(500, 9_900)),
	}
}).For("order", Order).For("product", Product)
