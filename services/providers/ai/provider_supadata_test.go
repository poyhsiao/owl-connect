package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const supadataTestCredentials = `{"apiKey":"supa-secret"}`

func newSupadataTestExecutor(t *testing.T, handler http.HandlerFunc) *supadataExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSupadataExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSupadataActions(t *testing.T) {
	t.Parallel()

	for action, path := range supadataPaths {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			input := map[string]any{}
			if action == "supadata.search_youtube" {
				input["query"] = "go"
			}
			executor := newSupadataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, path)
				}
				if got := r.Header.Get("x-api-key"); got != "supa-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if action == "supadata.search_youtube" && r.URL.Query().Get("query") != "go" {
					t.Errorf("query = %q", r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Credentials: supadataTestCredentials, Input: input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("output = %v", out)
			}
		})
	}
}

func TestSupadataValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSupadataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"supa-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supadata.get_account", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supadata.get_account", Credentials: supadataTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "supa-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supadata.unknown", Credentials: supadataTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSupadataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supadata.get_account", Credentials: supadataTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
