package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createConnectionRetirementsTable is the durable retirement fence: once a
// (workspace, provider, name) is retired, an in-flight authorization holding an
// older generation can no longer publish a credential
// (reference 0018_connection_retirement).
func createConnectionRetirementsTable(ctx context.Context) error {
	return schema.Create(ctx, "connection_retirements", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("connection_id").Nullable()
		table.String("provider").Length(100)
		table.String("name").Length(100)
		table.BigInteger("generation").Default(1)
		table.String("reason").Length(100).Nullable()
		table.ForeignID("retired_by").Nullable()
		table.Timestamps()
		table.Unique("workspace_id", "provider", "name")
	})
}
