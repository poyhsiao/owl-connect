package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const appdragTestCredentials = `{"apiKey":"test-key"}`

func newAppdragTestExecutor(t *testing.T, handler http.HandlerFunc) *appdragExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAppdragExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAppdragExecuteFunction(t *testing.T) {
	t.Parallel()

	var method, path, accept, contentType string
	var body map[string]any
	executor := newAppdragTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, accept, contentType = r.Method, r.URL.Path, r.Header.Get("accept"), r.Header.Get("content-type")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"status":true,"execTime":12,"billedTime":8,"payload":{"ok":1}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appdrag.execute_function",
		Input:       map[string]any{"folder": "shop", "functionName": "orders", "environment": "dev", "parameters": map[string]any{"limit": float64(5)}},
		Credentials: appdragTestCredentials,
	})
	if err != nil {
		t.Fatalf("execute_function: %v", err)
	}
	if method != http.MethodPost || path != "/dev/api/shop/orders" {
		t.Fatalf("request = %s %s", method, path)
	}
	if accept != appdragAccept || contentType != "application/json" {
		t.Fatalf("headers = %q %q", accept, contentType)
	}
	if body["APIKey"] != "test-key" || body["limit"] != float64(5) {
		t.Fatalf("body = %#v", body)
	}
	payload := out.(map[string]any)
	if payload["successful"] != true || payload["route"] == "" {
		t.Fatalf("payload = %#v", payload)
	}
	if payload["data"].(map[string]any)["execTime"] != float64(12) {
		t.Fatalf("data = %#v", payload["data"])
	}
}

func TestAppdragExecuteFunctionGET(t *testing.T) {
	t.Parallel()

	var query map[string][]string
	executor := newAppdragTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		_, _ = w.Write([]byte(`{"status":"ok","execTime":1,"billedTime":1,"payload":null}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appdrag.execute_function",
		Input:       map[string]any{"folder": "f", "functionName": "n", "method": "GET"},
		Credentials: appdragTestCredentials,
	})
	if err != nil {
		t.Fatalf("execute_function: %v", err)
	}
	if query["APIKey"][0] != "test-key" {
		t.Fatalf("query = %#v", query)
	}
}

func TestAppdragRedactsRouteAPIKey(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		method string
	}{
		{"GET", "GET"},
		{"POST", "POST"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newAppdragTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"status":true,"execTime":1,"billedTime":1,"payload":null}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "appdrag.execute_function",
				Input:       map[string]any{"folder": "f", "functionName": "n", "method": test.method},
				Credentials: appdragTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute_function: %v", err)
			}
			route, _ := out.(map[string]any)["route"].(string)
			if strings.Contains(route, "test-key") || strings.Contains(route, "APIKey") {
				t.Fatalf("route = %q, want API key removed", route)
			}
		})
	}
}

func TestAppdragDoesNotFollowRedirects(t *testing.T) {
	t.Parallel()

	var reachedTarget atomic.Bool
	target := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		reachedTarget.Store(true)
	})
	executor := newAppdragTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL+"/stolen")
		w.WriteHeader(http.StatusFound)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appdrag.execute_function",
		Input:       map[string]any{"folder": "f", "functionName": "n"},
		Credentials: appdragTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if reachedTarget.Load() {
		t.Fatal("request followed redirect to another host")
	}
}

func TestAppdragInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAppdragTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, input := range []map[string]any{
		{"functionName": "n"},
		{"folder": "f", "functionName": "n", "method": "TRACE"},
		{"folder": "f", "functionName": "n", "parameters": map[string]any{"APIKey": "other"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "appdrag.execute_function",
			Input:       input,
			Credentials: appdragTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestAppdragUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newAppdragTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appdrag.execute_function",
		Input:       map[string]any{"folder": "f", "functionName": "n"},
		Credentials: appdragTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAppdragCredentialError(t *testing.T) {
	t.Parallel()

	executor := newAppdragTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "appdrag.execute_function",
		Input:    map[string]any{"folder": "f", "functionName": "n"},
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
