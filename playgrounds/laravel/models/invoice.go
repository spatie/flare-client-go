package models

import "time"

// Invoice has no table, so each query of it fails.
type Invoice struct {
	ID        int64     `json:"id"`
	OrderID   int64     `json:"order_id"`
	Paid      bool      `json:"paid"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
