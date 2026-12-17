package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createRunsTable(ctx context.Context) error {
	return schema.Create(ctx, "runs", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("provider").Length(100)
		table.String("action").Length(200)
		table.String("kind").Length(20).Default("action")
		table.String("caller").Length(20)
		table.String("status").Length(20)
		table.Text("input_summary").Nullable()
		table.Text("output_summary").Nullable()
		table.Text("error_message").Nullable()
		table.Integer("duration_ms").Nullable()
		table.ForeignID("runtime_token_id").Nullable().Constrained().NullOnDelete()
		table.ForeignID("connection_id").Nullable().Constrained().NullOnDelete()
		table.Timestamps()
		table.Index("workspace_id", "created_at")
		table.Index("workspace_id", "provider", "action")
		table.Index("workspace_id", "status")
	})
}
