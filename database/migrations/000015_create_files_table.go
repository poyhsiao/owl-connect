package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createFilesTable(ctx context.Context) error {
	return schema.Create(ctx, "files", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("disk").Length(50).Default("s3")
		table.String("path").Length(500)
		table.String("filename")
		table.String("mime").Length(150).Nullable()
		table.BigInteger("size").Default(0)
		table.String("status").Length(20).Default("active")
		table.Timestamps()
		table.Unique("workspace_id", "path")
		table.Index("workspace_id", "id")
	})
}
