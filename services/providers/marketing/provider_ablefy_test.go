package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func ablefyTestExecutor(t *testing.T, handler http.HandlerFunc) *ablefyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAblefyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func ablefyExecute(executor *ablefyExecutor, actionID string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    actionID,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAblefyExecutorGetProduct(t *testing.T) {
	t.Parallel()
	executor := ablefyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/products/42" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("key") != "key-1" || r.URL.Query().Get("secret") != "secret-1" {
			t.Errorf("query = %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"id":42,"name":"Course"}`)
	})

	out, err := ablefyExecute(executor, "ablefy.get_product", map[string]any{"id": float64(42)}, `{"apiKey":"key-1","apiSecret":"secret-1"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	data, _ := result["data"].(map[string]any)
	if data["name"] != "Course" {
		t.Fatalf("result = %#v", result)
	}
}

func TestAblefyExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := ablefyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"id": 0}, {"id": "1"}, {"id": 1.5}} {
		_, err := ablefyExecute(executor, "ablefy.get_pricing_plan", input, `{"apiKey":"key-1","apiSecret":"secret-1"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ablefy.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAblefyExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
		{"non-json error", http.StatusBadGateway, `upstream exploded`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := ablefyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := ablefyExecute(executor, "ablefy.get_account", nil, `{"apiKey":"key-1","apiSecret":"secret-1"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAblefyExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := ablefyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{
		"",
		"not-json",
		`{"apiKey":"key-1"}`,
		`{"apiKey":"key-1","apiSecret":"  "}`,
		`{"apiSecret":"secret-1"}`,
	} {
		_, err := ablefyExecute(executor, "ablefy.list_products", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAblefyRedactsSecretsFromTransportError(t *testing.T) {
	t.Parallel()

	const apiKey, apiSecret = "ablefy-test-key", "ablefy-test-secret"
	executor := NewAblefyExecutor()
	executor.baseURL = "http://127.0.0.1:1"

	_, err := ablefyExecute(executor, "ablefy.get_account", nil, `{"apiKey":"`+apiKey+`","apiSecret":"`+apiSecret+`"}`)
	if err == nil {
		t.Fatal("expected a transport error")
	}
	for _, secret := range []string{apiKey, apiSecret} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("transport error leaked %q: %v", secret, err)
		}
	}
}
