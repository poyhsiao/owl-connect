package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addRevocationOutcomeToConnectionRetirements records the best-effort OAuth
// token revocation result of a retired Connection (done/failed/unsupported/skipped).
func addRevocationOutcomeToConnectionRetirements(ctx context.Context) error {
	return schema.Alter(ctx, "connection_retirements", func(table *schema.Blueprint) {
		table.String("revocation_outcome").Length(20).Nullable()
	})
}
