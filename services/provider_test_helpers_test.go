package services

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
)

func assertRuntimeCode(t *testing.T, err error, code string) {
	t.Helper()

	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Code != code {
		t.Fatalf("error = %v, want runtime code %q", err, code)
	}
}

func newProviderTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}
