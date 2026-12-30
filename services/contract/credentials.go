package contract

import (
	"context"

	"app/models"
)

// ConnectionStatusError translates a Connection's status into the wire error
// callers return when the Connection cannot be used. One rule serves runtime,
// triggers and OAuth credential resolution.
func ConnectionStatusError(connection *models.Connection) error {
	if connection.Status == models.ConnectionReauthRequired && connection.AuthType == models.AuthOAuth2 {
		return Errorf(ErrOAuthReauthRequired, "OAuth authorization is no longer valid. Reconnect %s.", connection.Provider)
	}

	return Errorf(ErrConnectionInactive, "Connection %q is %s.", connection.Name, string(connection.Status))
}

// CredentialIdentity is the provider-side identity a credential resolves to.
// AccountID is empty when the provider has no identity query action, in which
// case a Connection is stored with a NULL provider_account_id.
type CredentialIdentity struct {
	AccountID string
	// Queried reports that the provider actually performed an identity
	// query. Providers without one leave it false: nothing was verified.
	Queried bool
}

// CredentialValidator verifies a credential before a Connection stores or
// rotates it. A returned error aborts the write.
type CredentialValidator interface {
	Validate(ctx context.Context, provider, credential string) (CredentialIdentity, error)
}

// IdentityQuerier is implemented by a provider executor that can resolve the
// authenticated account from a credential: its identity query action. A
// credential the provider rejects must be reported as ErrCredentialInvalid so
// background revalidation can tell it apart from a transient failure.
type IdentityQuerier interface {
	QueryIdentity(ctx context.Context, credential string) (string, error)
}

// OAuthIdentityQuerier is implemented by a provider executor that can resolve
// the provider account of an OAuth2 credential. Providers that only validate
// api_key/custom_credential identities do not implement it, so an OAuth2
// connection stores a NULL provider_account_id instead of failing completion.
type OAuthIdentityQuerier interface {
	QueryOAuthIdentity(ctx context.Context, credential string) (string, error)
}
