package marketing

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestBatch9ProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for name, proxy := range map[string]contract.ProxyExecutor{
		"buttondown":       NewButtondownProxy(),
		"callrail":         NewCallrailProxy(),
		"campaign_cleaner": NewCampaignCleanerProxy(),
		"cardly":           NewCardlyProxy(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{Path: "/v1", Credentials: ""})
			providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
		})
	}
}

func TestBatch10ProxyAuthorizesBearer(t *testing.T) {
	t.Parallel()

	for name, authorize := range map[string]func(string) (string, string){
		"chatarmin":   NewChatarminProxy().forward.Authorize,
		"chattermill": NewChattermillProxy().forward.Authorize,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if header, value := authorize("secret"); header != "Authorization" || value != "Bearer secret" {
				t.Fatalf("authorize = %s %q", header, value)
			}
		})
	}
}
