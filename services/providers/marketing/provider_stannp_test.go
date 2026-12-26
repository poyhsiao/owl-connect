package marketing

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const stannpTestCredentials = `{"apiKey":"stannp-secret","region":"eu"}`

func newStannpTestExecutor(t *testing.T, handler http.HandlerFunc) *stannpExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStannpExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStannpActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path, body string
		input                      map[string]any
		response                   string
	}{
		{"stannp.get_account_balance", http.MethodGet, "/v1/accounts/balance", "", nil, `{"success":true,"data":{"balance":"100.00"}}`},
		{"stannp.list_recipients", http.MethodGet, "/v1/recipients/list?limit=5", "", map[string]any{"limit": 5}, `{"success":true,"data":[{"id":1}]}`},
		{"stannp.get_recipient", http.MethodGet, "/v1/recipients/get/7", "", map[string]any{"recipientId": 7}, `{"success":true,"data":{"id":7}}`},
		{"stannp.create_recipient", http.MethodPost, "/v1/recipients/new", "firstname=Ada", map[string]any{"firstname": "Ada"}, `{"success":true,"data":{"id":"8","valid":"1"}}`},
		{"stannp.delete_recipient", http.MethodPost, "/v1/recipients/delete", "id=7", map[string]any{"recipientId": 7}, `{"success":true,"data":1}`},
		{"stannp.list_groups", http.MethodGet, "/v1/groups/list", "", nil, `{"success":true,"data":[{"id":3}]}`},
		{"stannp.create_group", http.MethodPost, "/v1/groups/new", "name=VIP", map[string]any{"name": "VIP"}, `{"success":true,"data":"9"}`},
		{"stannp.add_recipients_to_group", http.MethodPost, "/v1/groups/add/9", "recipients=1%2C2", map[string]any{"groupId": 9, "recipientIds": []any{1, 2}}, `{"success":true,"data":2}`},
		{"stannp.remove_recipients_from_group", http.MethodPost, "/v1/groups/remove/9", "recipients=1", map[string]any{"groupId": 9, "recipientIds": []any{1}}, `{"success":true,"data":1}`},
		{"stannp.delete_group", http.MethodPost, "/v1/groups/delete", "delete_recipients=true&id=9", map[string]any{"groupId": 9, "deleteRecipients": true}, `{"success":true,"data":1}`},
		{"stannp.validate_address", http.MethodPost, "/v1/addresses/validate", "address1=1+Main+St", map[string]any{"address1": "1 Main St"}, `{"success":true,"data":{"is_valid":"1"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStannpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("stannp-secret:"))
				if r.Header.Get("authorization") != wantAuth {
					t.Errorf("authorization = %q, want %q", r.Header.Get("authorization"), wantAuth)
				}
				if tc.body != "" {
					body := make([]byte, r.ContentLength)
					_, _ = r.Body.Read(body)
					if !strings.Contains(string(body), tc.body) {
						t.Errorf("body = %q, want %q", body, tc.body)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: stannpTestCredentials, Input: tc.input,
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

func TestStannpValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newStannpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"stannp-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stannp.get_account_balance", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stannp.create_recipient", Credentials: stannpTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stannp.get_account_balance", Credentials: stannpTestCredentials})
	if err == nil || strings.Contains(err.Error(), "stannp-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stannp.unknown", Credentials: stannpTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
