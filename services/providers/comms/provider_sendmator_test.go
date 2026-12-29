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

const sendmatorTestCredentials = `{"apiKey":"sendmator-secret","teamId":"team-1"}`

func newSendmatorTestExecutor(t *testing.T, handler http.HandlerFunc) *sendmatorExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSendmatorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSendmatorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"sendmator.list_contacts", http.MethodGet, "/contacts?limit=10", map[string]any{"limit": 10}, `{"data":[{"id":"C1"}],"has_more":true,"next_cursor":"cur"}`},
		{"sendmator.create_contact", http.MethodPost, "/contacts", map[string]any{"email": "a@example.com", "tags": []any{"vip"}}, `{"id":"C1"}`},
		{"sendmator.get_contact", http.MethodGet, "/contacts/C1", map[string]any{"contact_id": "C1"}, `{"id":"C1"}`},
		{"sendmator.update_contact", http.MethodPut, "/contacts/C1", map[string]any{"contact_id": "C1", "first_name": "Ada"}, `{"id":"C1"}`},
		{"sendmator.delete_contact", http.MethodDelete, "/contacts/C1", map[string]any{"contact_id": "C1"}, `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSendmatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if got := r.Header.Get("X-API-Key"); got != "sendmator-secret" {
					t.Errorf("X-API-Key = %q", got)
				}
				if got := r.Header.Get("X-Team-ID"); got != "team-1" {
					t.Errorf("X-Team-ID = %q", got)
				}
				if r.Method == http.MethodPost || r.Method == http.MethodPut {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sendmatorTestCredentials, Input: tc.input,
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

func TestSendmatorValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSendmatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sendmator-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendmator.list_contacts", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendmator.get_contact", Credentials: sendmatorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendmator.list_contacts", Credentials: sendmatorTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sendmator-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendmator.unknown", Credentials: sendmatorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSendmatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendmator.list_contacts", Credentials: sendmatorTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
