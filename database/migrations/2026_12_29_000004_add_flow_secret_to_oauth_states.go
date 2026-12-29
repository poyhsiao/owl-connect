package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addFlowSecretToOAuthStates stores the hash of the browser-bound flow secret
// that must accompany a callback before its state can be consumed.
func addFlowSecretToOAuthStates(ctx context.Context) error {
	return schema.Alter(ctx, "oauth_states", func(table *schema.Blueprint) {
		table.String("flow_secret_hash").Length(64).Nullable()
	})
}
