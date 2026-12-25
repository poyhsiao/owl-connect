package feature_test

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/services/catalog"
	"app/services/contract"
)

// The Appcues proxy sends Basic auth derived from the forwarded credential,
// so the sent authorization value is redacted from echoed upstream responses.
func TestAppcuesProxyForwardsAndRedactsBasicCredential(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())
	encoded := base64.StdEncoding.EncodeToString([]byte("key:secret"))
	fake := httpclienttest.New(client).
		Respond("api.appcues.com/*", httpclienttest.JSON(map[string]any{"echo": "Basic " + encoded}))

	provider, ok := catalog.DefaultCatalog().Provider("appcues")
	if !ok || provider.Proxy == nil {
		t.Fatalf("appcues proxy is not registered")
	}
	response, err := provider.Proxy.Proxy(client.Context(), contract.ProxyRequest{
		Service:     "appcues",
		Method:      http.MethodGet,
		Path:        "/v2/accounts/acct/flows-v2",
		Credentials: `{"apiKey":"key","apiSecret":"secret","accountId":"acct"}`,
	})
	if err != nil {
		t.Fatalf("Proxy() error = %v", err)
	}
	if response.Status != http.StatusOK {
		t.Fatalf("status = %d", response.Status)
	}
	if strings.Contains(string(response.Body), encoded) {
		t.Fatalf("body = %q, want the credential redacted", response.Body)
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return req.HasHeader("Authorization", "Basic "+encoded)
	})
}
