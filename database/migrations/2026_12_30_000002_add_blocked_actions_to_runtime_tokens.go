package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addBlockedActionsToRuntimeTokens allows token-level action denials alongside
// token grants, matching the reference token policy.
func addBlockedActionsToRuntimeTokens(ctx context.Context) error {
	return schema.Alter(ctx, "runtime_tokens", func(table *schema.Blueprint) {
		table.JSONB("blocked_actions").Nullable()
	})
}
