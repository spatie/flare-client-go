package models

import "time"

// Order is an order of a customer, with the total in cents.
type Order struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Total     int64     `json:"total"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	User  *User       `json:"user,omitzero" model:"belongs_to"`
	Items []OrderItem `json:"items,omitzero" model:"has_many"`
}
