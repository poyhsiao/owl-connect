package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createRolePermissionTable(ctx context.Context) error {
	return schema.Create(ctx, "role_permission", func(table *schema.Blueprint) {
		table.ForeignID("role_id").Constrained().CascadeOnDelete()
		table.ForeignID("permission_id").Constrained().CascadeOnDelete()
		table.Primary("role_id", "permission_id")
	})
}
