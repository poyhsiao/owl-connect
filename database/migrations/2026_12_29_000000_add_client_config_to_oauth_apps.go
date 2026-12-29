package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addClientConfigToOAuthApps stores provider-declared extra OAuth client
// fields (ADR-0015/#295): non-secret values as JSON and secret-flagged values
// encrypted as one payload.
func addClientConfigToOAuthApps(ctx context.Context) error {
	return schema.Alter(ctx, "oauth_apps", func(table *schema.Blueprint) {
		table.JSONB("extra_fields").Nullable()
		table.Text("secret_fields").Nullable()
	})
}
