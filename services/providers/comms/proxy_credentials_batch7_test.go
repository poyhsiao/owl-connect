package comms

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
		"bird":     NewBirdProxy(),
		"bot_star": NewBotStarProxy(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{Path: "/v1", Credentials: ""})
			providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
		})
	}
}
