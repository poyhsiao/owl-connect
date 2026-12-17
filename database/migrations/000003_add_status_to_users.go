package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addStatusToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("status").Length(20).Default("pending")
		table.Timestamp("suspended_at").Nullable()
	})
}
