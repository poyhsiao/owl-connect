package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createRuntimePoliciesTable(ctx context.Context) error {
	return schema.Create(ctx, "runtime_policies", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.JSONB("allowed_actions").Nullable()
		table.JSONB("blocked_actions").Nullable()
		table.JSONB("allowed_proxies").Nullable()
		table.JSONB("blocked_proxies").Nullable()
		table.JSONB("allowed_triggers").Nullable()
		table.JSONB("blocked_triggers").Nullable()
		table.JSONB("blocked_connections").Nullable()
		table.Timestamps()
		table.Unique("workspace_id")
	})
}
