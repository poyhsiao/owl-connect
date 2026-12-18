package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addRunAuditColumnsToRuns extends runs with what the run audit needs (issue
// #23): service names the provider service that ran, and caller records the
// entry point (http, mcp, web).
//
// Forward-only backfill: legacy rows have an empty service (their action id
// prefix is the only hint) and caller falls back to http, which is how every
// call arrived before MCP existed.
func addRunAuditColumnsToRuns(ctx context.Context) error {
	return schema.Alter(ctx, "runs", func(table *schema.Blueprint) {
		table.String("service").Length(100).Default("")
		table.String("caller").Length(20).Default("http").Change()
		table.Index("created_at", "id")
	})
}
