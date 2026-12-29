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
