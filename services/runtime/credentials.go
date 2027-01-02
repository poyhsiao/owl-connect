package runtime

import (
	"context"

	"app/models"
	"app/services/contract"
)

// CredentialResolver resolves the credential handed to a provider executor,
// including OAuth2 enrichment and refresh. connections.Service satisfies it.
type CredentialResolver interface {
	ResolveCredential(ctx context.Context, connection *models.Connection, provider *contract.Provider) (*models.Connection, string, error)
}

// ResolveExecutionCredential returns the Connection identity and credential
// an executor must use. Runtime and trigger callers all go through this seam
// so a refresh's post-refresh identity replaces the caller's stale row.
func ResolveExecutionCredential(ctx context.Context, resolver CredentialResolver, connection *models.Connection, provider *contract.Provider) (*models.Connection, string, error) {
	if resolver == nil {
		if connection.Status != models.ConnectionActive {
			return connection, "", contract.ConnectionStatusError(connection)
		}
		return connection, connection.CredentialJSON(), nil
	}

	return resolver.ResolveCredential(ctx, connection, provider)
}
