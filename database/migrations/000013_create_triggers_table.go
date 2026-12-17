package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createTriggersTable(ctx context.Context) error {
	return schema.Create(ctx, "triggers", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("provider").Length(100)
		table.String("trigger_id").Length(200)
		table.String("operation").Length(30)
		table.JSONB("config").Nullable()
		table.Text("checkpoint").Nullable()
		table.String("status").Length(20).Default("active")
		table.Timestamps()
		table.Unique("workspace_id", "provider", "trigger_id", "operation")
		table.Index("workspace_id", "provider", "trigger_id")
		table.Index("workspace_id", "status", "operation")
	})
}
