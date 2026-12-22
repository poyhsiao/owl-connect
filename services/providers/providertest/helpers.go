package providertest

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
)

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
