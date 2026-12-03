package models

import "time"

// OrderItem is a product in an order, with the price in cents at the time of the order.
type OrderItem struct {
	ID        int64     `json:"id"`
	OrderID   int64     `json:"order_id"`
	ProductID int64     `json:"product_id"`
	Quantity  int64     `json:"quantity"`
	Price     int64     `json:"price"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	Order   *Order   `json:"order,omitzero" model:"belongs_to"`
	Product *Product `json:"product,omitzero" model:"belongs_to"`
}

func (i OrderItem) Subtotal() int64 {
	return i.Price * i.Quantity
}
