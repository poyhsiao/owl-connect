package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createManagedProjectTable is the deployment singleton that holds the SaaS
// project identity and its encrypted project key (reference 0014_saas_project,
// ADR-0012). The key column is text but is always written through
// crypt.Encrypted, never as plaintext.
func createManagedProjectTable(ctx context.Context) error {
	return schema.Create(ctx, "managed_project", func(table *schema.Blueprint) {
		table.Integer("id").Primary()
		table.String("managed_project_id").Length(100).Unique()
		table.String("project_id").Length(100)
		table.String("base_url").Length(255)
		table.Text("value")
		table.Integer("cleanup_paused").Default(0)
		table.Check("managed_project_singleton_check", "id = 1")
	})
}
