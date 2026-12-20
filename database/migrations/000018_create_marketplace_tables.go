package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// Marketplace configuration is platform-wide (no workspace_id, ADR-0006 scope),
// while provider preferences belong to a Workspace and replace the upstream
// global single-row table.
func createMarketplaceConfigTable(ctx context.Context) error {
	return schema.Create(ctx, "marketplace_config", func(table *schema.Blueprint) {
		table.ID()
		table.Text("discovery_url").Nullable()
		table.Text("api_key").Nullable()
		table.Boolean("enabled").Default("false")
		table.JSONB("providers").Nullable()
		table.Timestamps()
	})
}

func createProviderPreferencesTable(ctx context.Context) error {
	return schema.Create(ctx, "provider_preferences", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("service")
		table.Boolean("enabled").Default("true")
		table.Timestamps()
		table.Unique("workspace_id", "service")
	})
}
