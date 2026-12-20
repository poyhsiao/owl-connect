package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addSaasColumnsToConnections records where a Connection's credential lives
// (reference 0014_saas_project). The default keeps every existing Connection
// self-hosted; managed_project_id and the remote identifiers are only set for
// source = 'saas'.
func addSaasColumnsToConnections(ctx context.Context) error {
	return schema.Alter(ctx, "connections", func(table *schema.Blueprint) {
		table.String("source").Length(20).Default("local")
		table.String("managed_project_id").Length(100).Nullable()
		table.String("provider_config_id").Length(100).Nullable()
		table.String("external_user_id").Length(100).Nullable()
		table.String("remote_account_id").Length(100).Nullable()
		table.String("local_request_id").Length(100).Nullable()
		table.Check("connections_source_check", "source in ('local', 'saas')")
		table.Index("managed_project_id")
	})
}
