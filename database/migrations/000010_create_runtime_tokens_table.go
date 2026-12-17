package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createRuntimeTokensTable(ctx context.Context) error {
	return schema.Create(ctx, "runtime_tokens", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("name").Length(100)
		table.String("token_hash").Length(64).Unique()
		table.String("token_prefix").Length(16)
		table.JSONB("allowed_actions").Nullable()
		table.JSONB("allowed_proxies").Nullable()
		table.JSONB("allowed_triggers").Nullable()
		table.JSONB("allowed_connections").Nullable()
		table.Timestamp("last_used_at").Nullable()
		table.Timestamp("revoked_at").Nullable()
		table.Timestamp("expires_at").Nullable()
		table.Timestamps()
		table.Index("workspace_id", "id")
		table.Index("workspace_id", "revoked_at")
	})
}
