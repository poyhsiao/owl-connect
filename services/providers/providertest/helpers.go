package providertest

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

// ProxyTestContext returns an application context for HTTPProxyExecutor tests.
func ProxyTestContext(t *testing.T) context.Context {
	t.Helper()

	cfg := config.FromEnv(config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}))

	return laraveltest.New(t, laravel.Options{Config: cfg}).Context()
}

// PublicResolve satisfies proxy host checks while letting the transport reach
// a loopback test server.
func PublicResolve(string) ([]net.IP, error) {
	return []net.IP{net.ParseIP("203.0.113.10")}, nil
}

func AssertRuntimeCode(t *testing.T, err error, code string) {
	t.Helper()

	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Code != code {
		t.Fatalf("error = %v, want runtime code %q", err, code)
	}
}

func RequireRuntimeStatus(t *testing.T, err error, code string, status int) {
	t.Helper()

	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) {
		t.Fatalf("error = %v, want a contract.RuntimeError", err)
	}
	if runtimeError.Code != code || runtimeError.Status != status {
		t.Fatalf("error = %s/%d, want %s/%d (%s)", runtimeError.Code, runtimeError.Status, code, status, runtimeError.Message)
	}
}

func NewProviderTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}
