package productivity

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestBatchProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for name, proxy := range map[string]contract.ProxyExecutor{
		"bloomerang": NewBloomerangProxy(),
		"boldsign":   NewBoldSignProxy(),
		"boloforms":  NewBoloFormsProxy(),
		"booqable":   NewBooqableProxy(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{Path: "/v1", Credentials: ""})
			providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
		})
	}
}

func TestCertifierProxyAuthorizesBearer(t *testing.T) {
	t.Parallel()

	if header, value := NewCertifierProxy().forward.Authorize("secret"); header != "Authorization" || value != "Bearer secret" {
		t.Fatalf("authorize = %s %q", header, value)
	}
}
