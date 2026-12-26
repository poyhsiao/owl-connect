package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const owlProtocolTestCredentials = `{"apiKey":"owl-secret"}`

func newOwlProtocolTestExecutor(t *testing.T, handler http.HandlerFunc) *owlProtocolExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOwlProtocolExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOwlProtocolActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
	}{
		{action: "owl_protocol.get_project_info", wantMethod: http.MethodGet, wantPath: "/api/project/info"},
		{action: "owl_protocol.get_project_token", input: map[string]any{"chainId": 137, "address": "0xabc", "tokenId": "1"}, wantMethod: http.MethodGet, wantPath: "/api/project/contract/137/0xabc/token/1"},
		{action: "owl_protocol.patch_project_token", input: map[string]any{"chainId": 137, "address": "0xabc", "tokenId": "1", "metadata": map[string]any{"name": "NFT"}}, wantMethod: http.MethodPatch, wantPath: "/api/project/contract/137/0xabc/token/1", wantBody: map[string]any{"metadata": map[string]any{"name": "NFT"}}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newOwlProtocolTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "owl-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if _, ok := body["metadata"].(map[string]any); !ok {
						t.Errorf("metadata missing from body: %v", body)
					}
				}
				_, _ = w.Write([]byte(`{"slug":"demo"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: owlProtocolTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestOwlProtocolValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOwlProtocolTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"owl-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "owl_protocol.get_project_info", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "owl_protocol.get_project_token", Credentials: owlProtocolTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "owl_protocol.patch_project_token", Credentials: owlProtocolTestCredentials, Input: map[string]any{"chainId": 1, "address": "0x1", "tokenId": "1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "owl_protocol.get_project_info", Credentials: owlProtocolTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "owl-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "owl_protocol.unknown", Credentials: owlProtocolTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
