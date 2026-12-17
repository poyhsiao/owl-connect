package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createIdempotencyRecordsTable(ctx context.Context) error {
	return schema.Create(ctx, "idempotency_records", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("key").Length(200)
		table.String("scope").Length(100)
		table.Text("request_hash").Nullable()
		table.Text("response_body").Nullable()
		table.Integer("response_status").Nullable()
		table.Timestamp("expires_at")
		table.Timestamps()
		table.Unique("workspace_id", "scope", "key")
		table.Index("workspace_id", "expires_at")
	})
}
