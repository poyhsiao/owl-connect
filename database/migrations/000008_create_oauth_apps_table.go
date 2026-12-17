package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createOauthAppsTable(ctx context.Context) error {
	return schema.Create(ctx, "oauth_apps", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("provider").Length(100)
		table.String("name")
		table.String("client_id")
		table.Text("client_secret").Nullable()
		table.JSONB("scopes").Nullable()
		table.JSONB("redirect_uris").Nullable()
		table.Timestamps()
		table.Unique("workspace_id", "provider")
		table.Index("workspace_id", "id")
	})
}
