package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sendblueTestCredentials = `{"apiKey":"sendblue-key","apiSecret":"sendblue-secret"}`

func newSendblueTestExecutor(t *testing.T, handler http.HandlerFunc) *sendblueExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSendblueExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSendblueActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"sendblue.list_contacts", http.MethodGet, "/api/v2/contacts?limit=100&offset=0", nil, `[{"number":"+15550001111"}]`},
		{"sendblue.count_contacts", http.MethodGet, "/api/v2/contacts/count", nil, `{"count":1}`},
		{"sendblue.get_contact", http.MethodGet, "/api/v2/contacts/%2B15550001111", map[string]any{"number": "+15550001111"}, `{"number":"+15550001111"}`},
		{"sendblue.delete_contact", http.MethodDelete, "/api/v2/contacts/%2B15550001111", map[string]any{"number": "+15550001111"}, `{}`},
		{"sendblue.update_contact", http.MethodPut, "/api/v2/contacts/%2B15550001111", map[string]any{"number": "+15550001111", "name": "Ada"}, `{"name":"Ada"}`},
		{"sendblue.create_contact", http.MethodPost, "/api/v2/contacts", map[string]any{"number": "+15550001111"}, `{"number":"+15550001111"}`},
		{"sendblue.bulk_create_contacts", http.MethodPost, "/api/v2/contacts/bulk", map[string]any{"contacts": []any{}}, `{"created":0}`},
		{"sendblue.bulk_delete_contacts", http.MethodDelete, "/api/v2/contacts", map[string]any{"numbers": []any{"+15550001111"}}, `{"deleted":1}`},
		{"sendblue.set_contact_opt_out", http.MethodPost, "/api/v2/contacts/opt-out", map[string]any{"number": "+15550001111"}, `{"opted_out":true}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSendblueTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if got := r.Header.Get("sb-api-key-id"); got != "sendblue-key" {
					t.Errorf("sb-api-key-id = %q", got)
				}
				if got := r.Header.Get("sb-api-secret-key"); got != "sendblue-secret" {
					t.Errorf("sb-api-secret-key = %q", got)
				}
				if tc.method == http.MethodPut || tc.method == http.MethodPost {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sendblueTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSendblueValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSendblueTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sendblue-key / sendblue-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendblue.list_contacts", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendblue.get_contact", Credentials: sendblueTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendblue.list_contacts", Credentials: sendblueTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sendblue-key") || strings.Contains(err.Error(), "sendblue-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendblue.unknown", Credentials: sendblueTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSendblueTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendblue.list_contacts", Credentials: sendblueTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
