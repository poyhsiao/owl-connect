package providers_test

import (
	"net"
	"testing"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/services/contract"
	"app/services/providers"
)

// The api_key proxy keeps its existing behavior: the Connection's apiKey is
// sent as Authorization: Bearer, caller-supplied Authorization is dropped, and
// the key is redacted from the response.
func TestHTTPProxyExecutorKeepsBearerCredentialBehavior(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())
	fake := httpclienttest.New(client).
		Respond("provider.test/*", httpclienttest.JSON(map[string]any{"echo": "secret-key"}))

	executor := providers.NewHTTPProxyExecutor()
	executor.Resolve = func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}

	res, err := executor.Proxy(client.Context(), contract.ProxyRequest{
		Method:      "GET",
		Path:        "/echo",
		Credentials: `{"baseUrl":"https://provider.test","apiKey":"secret-key"}`,
		Headers: map[string][]string{
			"Authorization": {"caller-value"},
			"X-Custom":      {"kept"},
		},
	})
	if err != nil {
		t.Fatalf("Proxy() error = %v", err)
	}
	if string(res.Body) != `{"echo":"[redacted]"}` {
		t.Fatalf("body = %q, want the apiKey redacted", res.Body)
	}

	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return req.HasHeader("Authorization", "Bearer secret-key") &&
			req.HasHeader("X-Custom", "kept") &&
			!req.HasHeader("Authorization", "caller-value")
	})
}
