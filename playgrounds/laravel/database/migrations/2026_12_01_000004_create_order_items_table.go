package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createOrderItemsTable(ctx context.Context) error {
	return schema.Create(ctx, "order_items", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("order_id").Constrained().CascadeOnDelete()
		table.ForeignID("product_id").Constrained()
		table.BigInteger("quantity")
		table.BigInteger("price")
		table.Timestamps()
	})
}
