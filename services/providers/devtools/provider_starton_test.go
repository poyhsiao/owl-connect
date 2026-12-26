package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const startonTestCredentials = `{"apiKey":"starton-secret"}`

func newStartonTestExecutor(t *testing.T, handler http.HandlerFunc) *startonExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStartonExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStartonActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"starton.list_pins", http.MethodGet, "/v3/ipfs/pin?limit=2", map[string]any{"limit": 2}, `{"items":[{"id":"p1"}],"meta":{"totalItems":1}}`},
		{"starton.get_pin", http.MethodGet, "/v3/ipfs/pin/p1", map[string]any{"id": "p1"}, `{"id":"p1"}`},
		{"starton.create_json_pin", http.MethodPost, "/v3/ipfs/json", map[string]any{"name": "note", "content": map[string]any{"hi": "there"}}, `{"id":"p2"}`},
		{"starton.pin_existing_file", http.MethodPost, "/v3/ipfs/pin", map[string]any{"cid": "bafy", "name": "file"}, `{"id":"p3"}`},
		{"starton.delete_pin", http.MethodDelete, "/v3/ipfs/pin/p1", map[string]any{"id": "p1"}, `true`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStartonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.Header.Get("x-api-key") != "starton-secret" {
					t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: startonTestCredentials, Input: tc.input,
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

func TestStartonValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newStartonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"starton-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "starton.list_pins", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "starton.create_json_pin", Credentials: startonTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "starton.list_pins", Credentials: startonTestCredentials})
	if err == nil || strings.Contains(err.Error(), "starton-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "starton.unknown", Credentials: startonTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
