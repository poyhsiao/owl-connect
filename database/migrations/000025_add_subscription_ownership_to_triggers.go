package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addSubscriptionOwnershipToTriggers records which Runtime Token created a
// Trigger subscription and which Connection it is bound to (reference
// 0017_trigger_subscriptions). A triggers row is this project's subscription.
func addSubscriptionOwnershipToTriggers(ctx context.Context) error {
	return schema.Alter(ctx, "triggers", func(table *schema.Blueprint) {
		table.ForeignID("token_id").Nullable().References("runtime_tokens").NullOnDelete()
		table.ForeignID("connection_id").Nullable().Constrained().NullOnDelete()
		table.Index("token_id")
		table.Index("connection_id")
	})
}
