package seeders

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/factory"
	"go.laravel.com/hash"

	"app/database/factories"
	"app/models"
)

var All = []laravel.Seeder{
	{Name: "database", Run: database, WithoutEvents: true},
}

// database adds 24 customers, 30 products and 120 orders with one to four
// items each. The factories insert each row with its own query, so the trace
// of `migrate --seed` has hundreds of query spans.
func database(ctx context.Context) error {
	ctx = factory.WithFaker(ctx, &factory.Faker{Hasher: hash.From(ctx), Seed: 42})

	testUser, err := factories.User.Create(ctx, func(user *models.User) {
		user.Name = "Test User"
		user.Email = "test@example.com"
	})
	if err != nil {
		return err
	}

	customers, err := factories.User.CreateMany(ctx, 23)
	if err != nil {
		return err
	}
	customers = append(customers, testUser)

	products, err := factories.Product.CreateMany(ctx, 30)
	if err != nil {
		return err
	}

	for items := 1; items <= 4; items++ {
		_, err := factories.TotaledOrder.
			Has("items", items, factories.OrderItem).
			Recycle(customers, products).
			CreateMany(ctx, 30)
		if err != nil {
			return err
		}
	}

	return nil
}
