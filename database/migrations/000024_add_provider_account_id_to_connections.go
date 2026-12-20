package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addProviderAccountIDToConnections records the provider-side account a
// Connection authenticates as (reference 0017_trigger_subscriptions). It is
// nullable because an unverified credential has no known provider account.
func addProviderAccountIDToConnections(ctx context.Context) error {
	return schema.Alter(ctx, "connections", func(table *schema.Blueprint) {
		table.String("provider_account_id").Length(200).Nullable()
	})
}
