package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// extendTriggersForSubscriptions adds the subscription lifecycle fields
// (managed webhook state, lease/maintenance and resource configuration) and
// relaxes the original unique key so one Workspace can hold multiple
// subscriptions for the same trigger.
func extendTriggersForSubscriptions(ctx context.Context) error {
	return schema.Alter(ctx, "triggers", func(table *schema.Blueprint) {
		table.DropUnique("triggers_workspace_id_provider_trigger_id_operation_unique")
		table.String("mode").Length(20).Default("")
		table.String("request_key").Length(512).Nullable()
		table.Text("endpoint_url").Nullable()
		table.String("callback_nonce").Length(100).Nullable()
		table.Text("callback_secret").Nullable()
		table.JSONB("subscription").Nullable()
		table.TimestampTZ("reconcile_at").Nullable()
		table.TimestampTZ("maintenance_at").Nullable()
		table.String("lease_owner").Length(100).Nullable()
		table.TimestampTZ("lease_until").Nullable()
		table.String("provider_account_id").Length(255).Nullable()
		table.BigInteger("connection_revision").Default(0)
		table.Index("workspace_id", "status")
		table.Index("status", "maintenance_at")
	})
}
