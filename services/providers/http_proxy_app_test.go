package providers_test

import (
	"net"
	"testing"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

// The api_key proxy keeps its existing behavior: the Connection's apiKey is
// sent as Authorization: Bearer, caller-supplied Authorization is dropped, and
// the key is redacted from the response.
func TestHTTPProxyExecutorKeepsBearerCredentialBehavior(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())
	fake := httpclienttest.New(client).
		Respond("provider.test/*", httpclienttest.JSON(map[string]any{"echo": "secret-key"}))

	executor := providers.NewHTTPProxyExecutor()
	ctx := contract.WithEgressResolve(client.Context(), providertest.PublicResolve)

	res, err := executor.Proxy(ctx, contract.ProxyRequest{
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

func TestHTTPProxyExecutorObeysContextNetworkPolicy(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())
	fake := httpclienttest.New(client).
		Respond("provider.test/*", httpclienttest.JSON(map[string]any{"ok": true}))

	ctx := contract.WithEgressResolve(
		contract.WithNetworkPolicy(client.Context(), contract.NetworkPolicy{AllowPrivateNetwork: true}),
		func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("10.0.0.5")}, nil },
	)

	res, err := providers.NewHTTPProxyExecutor().Proxy(ctx, contract.ProxyRequest{
		Method:      "GET",
		Path:        "/echo",
		Credentials: `{"baseUrl":"https://provider.test","apiKey":"secret-key"}`,
	})
	if err != nil {
		t.Fatalf("Proxy() error = %v, want context policy to allow the target", err)
	}
	if string(res.Body) != `{"ok":true}` {
		t.Fatalf("body = %q", res.Body)
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool { return true })
}

func TestHTTPProxyExecutorContextPolicyStillBlocksLoopback(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())
	ctx := contract.WithEgressResolve(
		contract.WithNetworkPolicy(client.Context(), contract.NetworkPolicy{AllowPrivateNetwork: true}),
		func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("127.0.0.1")}, nil },
	)

	_, err := providers.NewHTTPProxyExecutor().Proxy(ctx, contract.ProxyRequest{
		Method:      "GET",
		Path:        "/echo",
		Credentials: `{"baseUrl":"https://provider.test","apiKey":"secret-key"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProxyTargetBlocked.Code)
}
