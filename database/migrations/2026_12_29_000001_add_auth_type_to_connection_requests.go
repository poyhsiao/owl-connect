package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addAuthTypeToConnectionRequests records which Connection auth type a
// request creates, so an OAuth2 request is settled as oauth2 instead of the
// default api_key.
func addAuthTypeToConnectionRequests(ctx context.Context) error {
	return schema.Alter(ctx, "connection_requests", func(table *schema.Blueprint) {
		table.String("auth_type").Length(30).Default("api_key")
	})
}
