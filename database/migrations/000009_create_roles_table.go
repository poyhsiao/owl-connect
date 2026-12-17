package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createRolesTable(ctx context.Context) error {
	return schema.Create(ctx, "roles", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("name").Length(100)
		table.String("description").Nullable()
		table.Boolean("is_template").Default(false)
		table.Timestamps()
		table.Unique("workspace_id", "name")
		table.Index("workspace_id", "id")
	})
}
