package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createSaasCleanupTable queues remote resources for release after their local
// owner is deleted (reference 0014_saas_project and 0015_saas_cleanup_runtime).
// A row stays pending for the cleanup job, or becomes manual with an error code
// when automatic cleanup gives up.
func createSaasCleanupTable(ctx context.Context) error {
	return schema.Create(ctx, "saas_cleanup", func(table *schema.Blueprint) {
		table.String("id").Primary()
		table.String("managed_project_id").Length(100)
		table.String("provider_config_id").Length(100)
		table.String("external_user_id").Length(100)
		table.String("remote_request_id").Length(100).Nullable()
		table.String("remote_account_id").Length(100).Nullable()
		table.String("status").Length(20).Default("pending")
		table.Integer("attempts").Default(0)
		table.BigInteger("next_attempt_at").Default(0)
		table.String("lease_id").Length(100).Nullable()
		table.BigInteger("lease_until").Nullable()
		table.BigInteger("created_at")
		table.String("error_code").Length(100).Nullable()
		table.String("service").Length(100).Nullable()
		table.Text("request_expires_at").Nullable()
		table.Check("saas_cleanup_status_check", "status in ('pending', 'manual')")
		table.Index("status", "next_attempt_at", "lease_until")
	})
}
