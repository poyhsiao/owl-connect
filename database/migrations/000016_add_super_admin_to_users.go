package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addSuperAdminToUsers adds the platform SuperAdmin flag (ADR-0006/0007).
// Forward-only fix: the flag was modeled before its column existed.
func addSuperAdminToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Boolean("is_super_admin").Default(false)
	})
}
