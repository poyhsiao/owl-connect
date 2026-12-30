package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addRemoteMetadataToRuns records the remote execution correlation ID and
// failure classification for SaaS and Marketplace executions.
func addRemoteMetadataToRuns(ctx context.Context) error {
	return schema.Alter(ctx, "runs", func(table *schema.Blueprint) {
		table.String("remote_execution_id").Length(256).Nullable()
		table.String("failure_kind").Length(32).Nullable()
	})
}
