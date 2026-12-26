package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const statamicTestCredentials = `{"apiKey":"statamic-secret"}`

func newStatamicTestExecutor(t *testing.T, handler http.HandlerFunc) *statamicExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStatamicExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStatamicActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"statamic.list_sites", http.MethodGet, "/sites", nil, `{"data":[{"name":"Main","key":"main","domains":["example.com"]}]}`},
		{"statamic.create_site", http.MethodPost, "/sites", map[string]any{"name": "Docs", "domain": "docs.example.com"}, `{"data":{"name":"Docs","key":"docs","domains":[]}}`},
		{"statamic.update_site", http.MethodPatch, "/sites/main", map[string]any{"key": "main", "name": "Primary"}, `{"data":{"name":"Primary","key":"main","domains":[]}}`},
		{"statamic.delete_site", http.MethodDelete, "/sites/main", map[string]any{"key": "main"}, `{"message":"Site deleted."}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStatamicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.Header.Get("authorization") != "Bearer statamic-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: statamicTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatalf("output = nil")
			}
		})
	}
}

func TestStatamicValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newStatamicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"statamic-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statamic.list_sites", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statamic.create_site", Credentials: statamicTestCredentials, Input: map[string]any{"name": "A", "domain": "a.com", "domains": []any{"a.com"}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statamic.delete_site", Credentials: statamicTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statamic.list_sites", Credentials: statamicTestCredentials})
	if err == nil || strings.Contains(err.Error(), "statamic-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statamic.unknown", Credentials: statamicTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
