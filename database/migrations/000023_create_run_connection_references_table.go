package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createRunConnectionReferencesTable pins each Run to the Connection
// revision it used. Connection rows have no foreign key on purpose: the
// reference must survive the connection being replaced or retired, and it
// carries the revision as a plain value so an update never rewrites history.
func createRunConnectionReferencesTable(ctx context.Context) error {
	return schema.Create(ctx, "run_connection_references", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("run_id").Constrained().CascadeOnDelete()
		table.BigInteger("connection_id")
		table.BigInteger("revision")
		table.Timestamp("created_at").Nullable()
		table.Index("run_id")
		table.Index("connection_id", "revision")
	})
}
