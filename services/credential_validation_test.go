package services

import (
	"context"
	"errors"
	"testing"
)

type identityExecutor struct{ err error }

func (identityExecutor) Execute(context.Context, ExecuteRequest) (any, error) { return nil, nil }

func (e identityExecutor) QueryIdentity(_ context.Context, credential string) (string, error) {
	if e.err != nil {
		return "", e.err
	}

	return "account:" + credential, nil
}

func TestCatalogCredentialValidatorQueriesProviderIdentity(t *testing.T) {
	catalog := NewCatalog(&Provider{Service: "identity", Executor: identityExecutor{}})

	identity, err := NewCatalogCredentialValidator(catalog).Validate(context.Background(), "identity", "secret")
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if identity.AccountID != "account:secret" || !identity.Queried {
		t.Fatalf("identity = %+v, want account:secret queried", identity)
	}
}

func TestCatalogCredentialValidatorAllowsProvidersWithoutIdentityQuery(t *testing.T) {
	catalog := NewCatalog(ExampleProvider())

	for _, provider := range []string{"example", "not-migrated"} {
		identity, err := NewCatalogCredentialValidator(catalog).Validate(context.Background(), provider, "secret")
		if err != nil {
			t.Fatalf("%s validate: %v", provider, err)
		}
		if identity.AccountID != "" || identity.Queried {
			t.Fatalf("%s identity = %+v, want empty and not queried", provider, identity)
		}
	}
}

func TestCatalogCredentialValidatorReturnsIdentityQueryError(t *testing.T) {
	catalog := NewCatalog(&Provider{Service: "identity", Executor: identityExecutor{err: errors.New("bad key")}})

	if _, err := NewCatalogCredentialValidator(catalog).Validate(context.Background(), "identity", "secret"); err == nil || err.Error() != "bad key" {
		t.Fatalf("err = %v, want bad key", err)
	}
}
