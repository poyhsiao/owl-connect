package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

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

// CatalogCredentialValidator validates credentials against the providers of a
// catalog. Providers whose executor implements IdentityQuerier are asked for
// the account identity; every other provider, including unmigrated ones, has
// no identity query and validates without a provider call.
type CatalogCredentialValidator struct {
	Catalog *Catalog
}

// NewCatalogCredentialValidator returns a validator over catalog.
func NewCatalogCredentialValidator(catalog *Catalog) *CatalogCredentialValidator {
	return &CatalogCredentialValidator{Catalog: catalog}
}

// Validate queries the provider identity when the provider exposes one.
func (v *CatalogCredentialValidator) Validate(ctx context.Context, provider, credential string) (CredentialIdentity, error) {
	if v == nil || v.Catalog == nil {
		return CredentialIdentity{}, nil
	}
	definition, ok := v.Catalog.Provider(provider)
	if !ok {
		return CredentialIdentity{}, nil
	}
	querier, ok := definition.Executor.(IdentityQuerier)
	if !ok {
		return CredentialIdentity{}, nil
	}
	accountID, err := querier.QueryIdentity(ctx, credential)
	if err != nil {
		return CredentialIdentity{}, err
	}

	return CredentialIdentity{AccountID: accountID, Queried: true}, nil
}

// maxExactFloat64Integer is the largest integer a float64 represents exactly.
const maxExactFloat64Integer = 1 << 53

// identityStatusError classifies an identity query response: a rejected
// credential is ErrCredentialInvalid, any other non-2xx stays a provider error.
func identityStatusError(label string, status int, message string) error {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return runtimeErr(ErrCredentialInvalid, "%s rejected the credential: %s", label, message)
	}
	if status < 200 || status >= 300 {
		return providerStatusError(status, message)
	}

	return nil
}

// providerIdentity picks the first non-empty identity field, in preference
// order, stringifying numeric ids so the stored account id is stable. It
// handles json.Number, which the exact identity decoders produce; a plain
// float64 above 2^53 has already lost digits and is skipped.
func providerIdentity(record map[string]any, fields ...string) (string, bool) {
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

// credentialRejected reports whether the provider rejected the credential,
// as opposed to a transient failure that a later pass should retry.
func credentialRejected(err error) bool {
	var runtimeError *RuntimeError

	return errors.As(err, &runtimeError) && runtimeError.Code == ErrCredentialInvalid.Code
}
