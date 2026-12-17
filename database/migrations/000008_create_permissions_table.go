package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPermissionsTable(ctx context.Context) error {
	return schema.Create(ctx, "permissions", func(table *schema.Blueprint) {
		table.ID()
		table.String("key").Length(80).Unique()
		table.String("label")
		table.String("group").Length(60)
		table.Timestamps()
	})
}
