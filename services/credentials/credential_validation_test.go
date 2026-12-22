package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"app/services/contract"
)

type identityExecutor struct{ err error }

func (identityExecutor) Execute(context.Context, contract.ExecuteRequest) (any, error) {
	return nil, nil
}

func (e identityExecutor) QueryIdentity(_ context.Context, credential string) (string, error) {
	if e.err != nil {
		return "", e.err
	}

	return "account:" + credential, nil
}

type providerLookup map[string]*contract.Provider

func (l providerLookup) Provider(service string) (*contract.Provider, bool) {
	provider, ok := l[service]

	return provider, ok
}

func TestProviderIdentityPrefersStableFields(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record map[string]any
		fields []string
		want   string
		ok     bool
	}{
		{"string id", map[string]any{"id": "acc-1", "email": "a@example.com"}, []string{"id", "email"}, "acc-1", true},
		{"numeric id", map[string]any{"id": float64(42)}, []string{"id"}, "42", true},
		{"exact numeric id", map[string]any{"id": json.Number("9007199254740993")}, []string{"id"}, "9007199254740993", true},
		{"zero id falls back", map[string]any{"id": float64(0), "email": "a@example.com"}, []string{"id", "email"}, "a@example.com", true},
		{"inexact id falls back", map[string]any{"id": float64(1<<53 + 2), "email": "a@example.com"}, []string{"id", "email"}, "a@example.com", true},
		{"no identity", map[string]any{"role": "user"}, []string{"id", "email"}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			identity, ok := ProviderIdentity(tc.record, tc.fields...)
			if identity != tc.want || ok != tc.ok {
				t.Fatalf("identity = %q, ok = %v; want %q, %v", identity, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestCatalogCredentialValidatorQueriesProviderIdentity(t *testing.T) {
	lookup := providerLookup{"identity": {Service: "identity", Executor: identityExecutor{}}}

	identity, err := NewCatalogCredentialValidator(lookup).Validate(context.Background(), "identity", "secret")
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if identity.AccountID != "account:secret" || !identity.Queried {
		t.Fatalf("identity = %+v, want account:secret queried", identity)
	}
}

func TestCatalogCredentialValidatorAllowsProvidersWithoutIdentityQuery(t *testing.T) {
	lookup := providerLookup{"example": {Service: "example"}}

	for _, provider := range []string{"example", "not-migrated"} {
		identity, err := NewCatalogCredentialValidator(lookup).Validate(context.Background(), provider, "secret")
		if err != nil {
			t.Fatalf("%s validate: %v", provider, err)
		}
		if identity.AccountID != "" || identity.Queried {
			t.Fatalf("%s identity = %+v, want empty and not queried", provider, identity)
		}
	}
}

func TestCatalogCredentialValidatorReturnsIdentityQueryError(t *testing.T) {
	lookup := providerLookup{"identity": {Service: "identity", Executor: identityExecutor{err: errors.New("bad key")}}}

	if _, err := NewCatalogCredentialValidator(lookup).Validate(context.Background(), "identity", "secret"); err == nil || err.Error() != "bad key" {
		t.Fatalf("err = %v, want bad key", err)
	}
}
