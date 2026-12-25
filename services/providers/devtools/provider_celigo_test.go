package devtools

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const celigoTestCredentials = `{"apiKey":"test-key"}`

func newCeligoTestExecutor(t *testing.T, handler http.HandlerFunc) *celigoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCeligoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCeligoListExports(t *testing.T) {
	t.Parallel()

	var path, authorization string
	executor := newCeligoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.Path, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`[{"_id":"e1","name":"Orders"},{"_id":"e2"}]`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "celigo.list_exports",
		Credentials: celigoTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_exports: %v", err)
	}
	if path != "/v1/exports" || authorization != "Bearer test-key" {
		t.Fatalf("request = %q %q", path, authorization)
	}
	exports := out.(map[string]any)["exports"].([]any)
	if len(exports) != 2 || exports[0].(map[string]any)["name"] != "Orders" {
		t.Fatalf("exports = %#v", exports)
	}
}

func TestCeligoGetFlow(t *testing.T) {
	t.Parallel()

	var path string
	executor := newCeligoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"flow":{"_id":"f1","name":"Sync"}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "celigo.get_flow",
		Input:       map[string]any{"flowId": "f1"},
		Credentials: celigoTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_flow: %v", err)
	}
	if path != "/v1/flows/f1" {
		t.Fatalf("path = %q", path)
	}
	flow := out.(map[string]any)["flow"].(map[string]any)
	if flow["name"] != "Sync" {
		t.Fatalf("flow = %#v", flow)
	}
}

func TestCeligoInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newCeligoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, input := range []map[string]any{
		{},
		{"exportId": ""},
		{"exportId": float64(3)},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "celigo.get_export",
			Input:       input,
			Credentials: celigoTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "celigo.list_exports",
		Credentials: `{"apiKey":"test-key","apiBaseUrl":"http://api.integrator.io"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestCeligoUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newCeligoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "celigo.list_flows",
		Credentials: celigoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestCeligoCredentialError(t *testing.T) {
	t.Parallel()

	executor := newCeligoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "celigo.list_flows"})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}

func TestCeligoMapError(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name         string
		status       int
		code         string
		mappedStatus int
	}{
		{"bad request", http.StatusBadRequest, "invalid_input", http.StatusUnprocessableEntity},
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"forbidden", http.StatusForbidden, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"server error", http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			providertest.RequireRuntimeStatus(t, celigoMapError(test.status, "boom", false), test.code, test.mappedStatus)
		})
	}
}
