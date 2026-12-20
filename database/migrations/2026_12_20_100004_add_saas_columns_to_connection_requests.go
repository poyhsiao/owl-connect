package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addSaasColumnsToConnectionRequests completes the hosted reference on a
// Connection Request (reference 0014_saas_project). kind, managed_project_id,
// provider_config_id, lease_id and poll_attempts already exist; this adds the
// remote identifiers, the poll schedule, the SaaS phase, the encrypted
// candidate credential and the return URI.
func addSaasColumnsToConnectionRequests(ctx context.Context) error {
	return schema.Alter(ctx, "connection_requests", func(table *schema.Blueprint) {
		table.String("external_user_id").Length(100).Nullable()
		table.String("remote_request_id").Length(100).Nullable()
		table.String("remote_account_id").Length(100).Nullable()
		table.BigInteger("lease_until").Nullable()
		table.BigInteger("next_poll_at").Default(0)
		table.String("saas_phase").Length(20).Nullable()
		table.Text("candidate_value").Nullable()
		table.Text("return_uri").Nullable()
		table.Check("connection_requests_kind_check", "kind in ('local', 'saas')")
		table.Check("connection_requests_saas_project_check", "kind = 'local' or managed_project_id is not null")
		table.Check("connection_requests_saas_phase_check", "saas_phase in ('creating', 'pending', 'candidate')")
		table.Index("managed_project_id")
	})
}
