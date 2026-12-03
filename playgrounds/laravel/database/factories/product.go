package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var Product = factory.New(func(fake *factory.Faker) models.Product {
	material := fake.Pick("Oak", "Walnut", "Steel", "Linen", "Ceramic", "Copper")
	thing := fake.Pick("desk", "lamp", "chair", "shelf", "mug")

	return models.Product{
		Name:  material + " " + thing,
		Price: int64(fake.Number(500, 9_900)),
		Stock: int64(fake.Number(40, 100)),
	}
})
