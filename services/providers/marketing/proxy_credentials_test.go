package marketing

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for name, proxy := range map[string]contract.ProxyExecutor{
		"anymail_finder": NewAnymailFinderProxy(),
		"apollo":         NewApolloProxy(),
		"appcues":        NewAppcuesProxy(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{Path: "/v1", Credentials: ""})
			providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
		})
	}
}

func TestAppgrowingMcpProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	_, err := NewAppgrowingMcpProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/mcp", Credentials: ""})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
