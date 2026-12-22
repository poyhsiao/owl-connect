package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/services/catalog"
	"app/services/contract"
)

// The Elasticsearch proxy forwards with the credential's own authorization
// scheme and redacts it from the response.
func TestElasticsearchProxyForwardsCredential(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())
	fake := httpclienttest.New(client).
		Respond("93.184.216.34/*", httpclienttest.JSON(map[string]any{"echo": "Basic dXNlcjpwYXNz"}))

	provider, ok := catalog.DefaultCatalog().Provider("elasticsearch")
	if !ok || provider.Proxy == nil {
		t.Fatalf("elasticsearch proxy is not registered")
	}
	response, err := provider.Proxy.Proxy(client.Context(), contract.ProxyRequest{
		Service:     "elasticsearch",
		Method:      "POST",
		Path:        "/_search",
		Query:       map[string][]string{"q": {"1"}},
		Body:        []byte(`{"query":{"match_all":{}}}`),
		ContentType: "application/json",
		Credentials: `{"baseUrl":"https://93.184.216.34","username":"user","password":"pass"}`,
	})
	if err != nil {
		t.Fatalf("Proxy() error = %v", err)
	}
	if response.Status != 200 {
		t.Fatalf("status = %d", response.Status)
	}
	if strings.Contains(string(response.Body), "dXNlcjpwYXNz") {
		t.Fatalf("body = %q, want the credential redacted", response.Body)
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return req.HasHeader("Authorization", "Basic dXNlcjpwYXNz")
	})
}
