package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// addBlockedActionsToRuntimeTokens allows token-level action denials alongside
// token grants, matching the reference token policy. Existing rows are
// backfilled because RuntimeToken.BlockedActions is a non-pointer db.JSON
// column that cannot scan SQL NULL.
func addBlockedActionsToRuntimeTokens(ctx context.Context) error {
	if err := schema.Alter(ctx, "runtime_tokens", func(table *schema.Blueprint) {
		table.JSONB("blocked_actions").Nullable()
	}); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `update runtime_tokens set blocked_actions = '[]'::jsonb where blocked_actions is null`)

	return err
}
