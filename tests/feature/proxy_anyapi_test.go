package feature_test

import (
	"net/http"
	"testing"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/services/catalog"
	"app/services/contract"
)

// The AnyAPI proxy injects X-API-Key after filtering caller headers, so a
// caller cannot override or leak the stored credential.
func TestAnyapiProxyProtectsCredentialHeader(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())
	fake := httpclienttest.New(client).
		Respond("api.getanyapi.com/*", httpclienttest.JSON(map[string]any{"ok": true}))

	provider, ok := catalog.DefaultCatalog().Provider("anyapi")
	if !ok || provider.Proxy == nil {
		t.Fatalf("anyapi proxy is not registered")
	}
	response, err := provider.Proxy.Proxy(client.Context(), contract.ProxyRequest{
		Service:     "anyapi",
		Method:      http.MethodGet,
		Path:        "/v1/user",
		Credentials: `{"apiKey":"test-key"}`,
		Headers: map[string][]string{
			"X-API-Key":     {"attacker-key"},
			"Authorization": {"Bearer attacker-key"},
			"Host":          {"attacker.example"},
			"X-Custom":      {"kept"},
		},
	})
	if err != nil {
		t.Fatalf("Proxy() error = %v", err)
	}
	if response.Status != http.StatusOK {
		t.Fatalf("status = %d", response.Status)
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return req.HasHeader("X-API-Key", "test-key") &&
			!req.HasHeader("X-API-Key", "attacker-key") &&
			!req.HasHeader("Authorization", "Bearer attacker-key") &&
			req.HasHeader("X-Custom", "kept")
	})
}
