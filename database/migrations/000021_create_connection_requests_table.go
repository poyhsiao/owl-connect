package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createConnectionRequestsTable records a pending connection authorization.
// A request belongs to a Workspace and moves initiated -> connected / failed /
// expired; local requests carry the credential, SaaS requests carry only a
// reference (managed project, provider config, lease, poll) per the glossary.
func createConnectionRequestsTable(ctx context.Context) error {
	return schema.Create(ctx, "connection_requests", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("provider").Length(100)
		table.String("name").Length(100).Default("default")
		table.String("kind").Length(20).Default("local")
		table.String("state").Length(64).Unique()
		table.String("status").Length(20).Default("initiated")
		table.ForeignID("connection_id").Nullable().Constrained().NullOnDelete()
		table.BigInteger("revision").Nullable()
		table.Text("value").Nullable()
		table.String("managed_project_id").Length(100).Nullable()
		table.String("provider_config_id").Length(100).Nullable()
		table.String("lease_id").Length(100).Nullable()
		table.Integer("poll_attempts").Default(0)
		table.String("error_code").Length(100).Nullable()
		table.Text("error_message").Nullable()
		table.Timestamp("expires_at")
		table.Timestamps()
		table.Index("workspace_id", "provider")
		table.Index("expires_at")
	})
}
