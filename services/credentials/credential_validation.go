// Package credentials validates Connection credentials and runs provider
// identity queries. It is a leaf: it depends only on the contract vocabulary
// and models, and callers supply the provider catalog and HTTP transport.
package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"app/models"
	"app/services/contract"
)

// ProviderIdentityLookup resolves a provider definition by service name. The
// catalog satisfies it; credentials never imports the catalog package.
type ProviderIdentityLookup interface {
	Provider(service string) (*contract.Provider, bool)
}

// CatalogCredentialValidator validates credentials against the providers of a
// catalog. Providers whose executor implements contract.IdentityQuerier are asked for
// the account identity; every other provider, including unmigrated ones, has
// no identity query and validates without a provider call.
type CatalogCredentialValidator struct {
	Providers ProviderIdentityLookup
}

// NewCatalogCredentialValidator returns a validator over providers.
func NewCatalogCredentialValidator(providers ProviderIdentityLookup) *CatalogCredentialValidator {
	return &CatalogCredentialValidator{Providers: providers}
}

// Validate queries the provider identity when the provider exposes one.
func (v *CatalogCredentialValidator) Validate(ctx context.Context, provider, credential string) (contract.CredentialIdentity, error) {
	ctx = contract.EnsureNetworkPolicy(ctx)
	if v == nil || v.Providers == nil {
		return contract.CredentialIdentity{}, nil
	}
	definition, ok := v.Providers.Provider(provider)
	if !ok {
		return contract.CredentialIdentity{}, nil
	}
	if oauth2Credential(credential) {
		querier, ok := definition.Executor.(contract.OAuthIdentityQuerier)
		if !ok {
			return contract.CredentialIdentity{}, nil
		}
		accountID, err := querier.QueryOAuthIdentity(ctx, credential)
		if err != nil {
			return contract.CredentialIdentity{}, err
		}

		return contract.CredentialIdentity{AccountID: accountID, Queried: true}, nil
	}
	querier, ok := definition.Executor.(contract.IdentityQuerier)
	if !ok {
		return contract.CredentialIdentity{}, nil
	}
	accountID, err := querier.QueryIdentity(ctx, credential)
	if err != nil {
		return contract.CredentialIdentity{}, err
	}

	return contract.CredentialIdentity{AccountID: accountID, Queried: true}, nil
}

// oauth2Credential reports whether credentials is an OAuth2 Connection
// credential rather than an api_key or custom_credential payload.
func oauth2Credential(credential string) bool {
	var header struct {
		AuthType string `json:"authType"`
	}
	return json.Unmarshal([]byte(credential), &header) == nil && header.AuthType == string(models.AuthOAuth2)
}

// maxExactFloat64Integer is the largest integer a float64 represents exactly.
const maxExactFloat64Integer = 1 << 53

// ProviderIdentity picks the first non-empty identity field, in preference
// order, stringifying numeric ids so the stored account id is stable. It
// handles json.Number, which the exact identity decoders produce; a plain
// float64 above 2^53 has already lost digits and is skipped.
func ProviderIdentity(record map[string]any, fields ...string) (string, bool) {
	for _, field := range fields {
		switch value := record[field].(type) {
		case string:
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed, true
			}
		case float64:
			if value != 0 && value <= maxExactFloat64Integer && value >= -maxExactFloat64Integer {
				return strconv.FormatFloat(value, 'f', -1, 64), true
			}
		case json.Number:
			if value != "0" {
				return value.String(), true
			}
		}
	}

	return "", false
}

// CredentialRejected reports whether the provider rejected the credential,
// as opposed to a transient failure that a later pass should retry.
func CredentialRejected(err error) bool {
	var runtimeError *contract.RuntimeError

	return errors.As(err, &runtimeError) && runtimeError.Code == contract.ErrCredentialInvalid.Code
}
