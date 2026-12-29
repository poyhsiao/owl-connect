package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createOauthStatesTable stores single-use local OAuth authorization states
// (ADR-0005/#296). The state is the capability a public callback carries back;
// the PKCE verifier is encrypted and expired rows are removed by the expire job.
func createOauthStatesTable(ctx context.Context) error {
	return schema.Create(ctx, "oauth_states", func(table *schema.Blueprint) {
		table.String("state").Length(64).Primary()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("provider").Length(100)
		table.String("connection_name").Length(100)
		table.BigInteger("oauth_app_id")
		table.Text("pkce_verifier").Nullable()
		table.Text("redirect_uri")
		table.JSONB("requested_scopes").Nullable()
		table.String("connection_request_state").Length(64)
		table.BigInteger("retirement_generation").Default(0)
		table.Timestamp("expires_at")
		table.Timestamps()
		table.Index("workspace_id", "provider")
		table.Index("expires_at")
	})
}
