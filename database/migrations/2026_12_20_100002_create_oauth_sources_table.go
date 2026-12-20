package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createOauthSourcesTable maps a provider service to its hosted OAuth source
// (reference 0014_saas_project). It coexists with oauth_apps: the Connection's
// source decides which one is used.
func createOauthSourcesTable(ctx context.Context) error {
	return schema.Create(ctx, "oauth_sources", func(table *schema.Blueprint) {
		table.String("service").Length(100).Primary()
		table.String("managed_project_id").Length(100)
		table.String("provider_config_id").Length(100)
		table.Index("managed_project_id")
	})
}
