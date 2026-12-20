package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addRevisionToConnections gives every connection a monotonically increasing
// revision so a Run can keep referencing the exact credential version it used
// even after the connection is updated (reference 0010_connection_revision).
func addRevisionToConnections(ctx context.Context) error {
	return schema.Alter(ctx, "connections", func(table *schema.Blueprint) {
		table.BigInteger("revision").Default(1)
	})
}
