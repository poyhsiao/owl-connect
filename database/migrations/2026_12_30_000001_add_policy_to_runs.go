package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addPolicyToRuns stores structured runtime policy decision evidence on runs
// so /api/runs can report why an execution was denied.
func addPolicyToRuns(ctx context.Context) error {
	return schema.Alter(ctx, "runs", func(table *schema.Blueprint) {
		table.JSONB("policy").Nullable()
	})
}
