package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createConnectionsTable(ctx context.Context) error {
	return schema.Create(ctx, "connections", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("provider").Length(100)
		table.String("name").Length(100)
		table.String("auth_type").Length(30)
		table.Text("credentials").Nullable()
		table.String("status").Length(20).Default("active")
		table.Text("metadata").Nullable()
		table.Timestamps()
		table.Unique("workspace_id", "provider", "name")
		table.Index("workspace_id", "provider", "name")
		table.Index("workspace_id", "auth_type")
	})
}
