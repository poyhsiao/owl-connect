package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createInstanceIdentityTable stores this deployment's identity at the managed
// SaaS service (reference 0014_saas_project). It is a deployment singleton:
// no Workspace owns it and no workspace-scoped query may return it.
func createInstanceIdentityTable(ctx context.Context) error {
	return schema.Create(ctx, "instance_identity", func(table *schema.Blueprint) {
		table.Integer("id").Primary()
		table.String("instance_id").Length(36).Unique()
		table.Check("instance_identity_singleton_check", "id = 1")
	})
}
