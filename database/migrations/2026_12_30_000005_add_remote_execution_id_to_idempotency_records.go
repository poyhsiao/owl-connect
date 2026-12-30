package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addRemoteExecutionIDToIdempotencyRecords keeps remote execution correlation
// metadata on idempotent action replays.
func addRemoteExecutionIDToIdempotencyRecords(ctx context.Context) error {
	return schema.Alter(ctx, "idempotency_records", func(table *schema.Blueprint) {
		table.String("remote_execution_id").Length(256).Nullable()
	})
}
