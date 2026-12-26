package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const passslotTestCredentials = `{"apiKey":"passslot-secret"}`

func newPassslotTestExecutor(t *testing.T, handler http.HandlerFunc) *passslotExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPassslotExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPassslotActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		body                 map[string]any
	}{
		{"passslot.list_templates", http.MethodGet, "/templates", nil, nil},
		{"passslot.list_pass_types", http.MethodGet, "/passtypes", nil, nil},
		{"passslot.list_passes", http.MethodGet, "/passes", nil, nil},
		{"passslot.list_passes", http.MethodGet, "/passes/PT1", map[string]any{"passTypeIdentifier": "PT1"}, nil},
		{"passslot.create_pass_from_template", http.MethodPost, "/templates/T1/pass", map[string]any{"templateId": "T1", "values": map[string]any{"name": "Ada"}}, map[string]any{"name": "Ada"}},
		{"passslot.get_pass_url", http.MethodGet, "/passes/PT1/SN1/url", map[string]any{"passTypeIdentifier": "PT1", "serialNumber": "SN1"}, nil},
		{"passslot.get_pass_values", http.MethodGet, "/passes/PT1/SN1/values", map[string]any{"passTypeIdentifier": "PT1", "serialNumber": "SN1"}, nil},
		{"passslot.update_pass_values", http.MethodPut, "/passes/PT1/SN1/values", map[string]any{"passTypeIdentifier": "PT1", "serialNumber": "SN1", "values": map[string]any{"points": 10}}, map[string]any{"points": float64(10)}},
		{"passslot.delete_pass", http.MethodDelete, "/passes/PT1/SN1", map[string]any{"passTypeIdentifier": "PT1", "serialNumber": "SN1"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.action+" "+tc.path, func(t *testing.T) {
			t.Parallel()
			executor := newPassslotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				want := "Basic " + base64.StdEncoding.EncodeToString([]byte("passslot-secret:"))
				if got := r.Header.Get("Authorization"); got != want {
					t.Errorf("authorization = %q", got)
				}
				if tc.body != nil {
					var body map[string]any
					_ = json.NewDecoder(r.Body).Decode(&body)
					for k, v := range tc.body {
						if body[k] != v {
							t.Errorf("body[%s] = %v, want %v", k, body[k], v)
						}
					}
				}
				_, _ = w.Write([]byte(`{"url":"https://example.com/pass","items":[]}`))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: passslotTestCredentials, Input: tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
		})
	}
}

func TestPassslotValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPassslotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"passslot-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "passslot.list_templates", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "passslot.delete_pass", Credentials: passslotTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "passslot.list_templates", Credentials: passslotTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "passslot-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "passslot.unknown", Credentials: passslotTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
