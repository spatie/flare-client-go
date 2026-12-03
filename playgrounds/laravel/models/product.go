package models

import (
	"context"
	"time"

	"go.laravel.com/model"
)

const (
	ProductListCacheKey = "shop:products"
	TopSellingCacheKey  = "shop:top-products"
)

// Product is a product of the shop, with the price in cents.
type Product struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Price     int64     `json:"price"`
	Stock     int64     `json:"stock"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	OrderItems         []OrderItem `json:"order_items,omitzero" model:"has_many"`
	OrderItemsQuantity *int64      `json:"order_items_quantity,omitzero" model:"sum=order_items.quantity"`
}

// TopProduct is a best selling product, with the number of items that the shop sold.
type TopProduct struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Sold int64  `json:"sold"`
}

// TopSellingProducts returns the five products that are in the most orders.
func TopSellingProducts(ctx context.Context) ([]TopProduct, error) {
	products, err := model.Query[Product]().
		WithSum("order_items", "quantity").
		OrderByCountDesc("order_items").
		OrderBy("id").
		Limit(5).
		Get(ctx)
	if err != nil {
		return nil, err
	}

	top := make([]TopProduct, len(products))
	for i, product := range products {
		top[i] = TopProduct{ID: product.ID, Name: product.Name}
		if product.OrderItemsQuantity != nil {
			top[i].Sold = *product.OrderItemsQuantity
		}
	}

	return top, nil
}
