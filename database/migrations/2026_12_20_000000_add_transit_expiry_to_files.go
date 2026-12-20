package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addTransitExpiryToFiles gives transit files a retention deadline (issue
// #21). Active files keep a null expiry and live until deleted.
func addTransitExpiryToFiles(ctx context.Context) error {
	return schema.Alter(ctx, "files", func(table *schema.Blueprint) {
		table.Timestamp("expires_at").Nullable()
		table.Index("status", "expires_at")
	})
}
