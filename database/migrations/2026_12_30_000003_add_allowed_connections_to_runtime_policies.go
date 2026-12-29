package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// addAllowedConnectionsToRuntimePolicies lets workspace policy explicitly
// allow connections for synthetic JWT principals, which carry no token grants.
// Existing rows are backfilled so db.JSON[[]string] never scans SQL NULL.
func addAllowedConnectionsToRuntimePolicies(ctx context.Context) error {
	if err := schema.Alter(ctx, "runtime_policies", func(table *schema.Blueprint) {
		table.JSONB("allowed_connections").Nullable()
	}); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `update runtime_policies set allowed_connections = '[]'::jsonb where allowed_connections is null`)

	return err
}
