package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const senderTestCredentials = `{"apiKey":"sender-secret"}`

func newSenderTestExecutor(t *testing.T, handler http.HandlerFunc) *senderExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSenderExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSenderActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"sender.list_subscribers", http.MethodGet, "/subscribers?page=1", map[string]any{"page": 1}, `{"data":[{"email":"a@example.com"}],"meta":{"total":1}}`},
		{"sender.get_subscriber", http.MethodGet, "/subscribers/a%40example.com", map[string]any{"identifier": "a@example.com"}, `{"data":{"email":"a@example.com"}}`},
		{"sender.create_subscriber", http.MethodPost, "/subscribers", map[string]any{"email": "a@example.com"}, `{"success":true,"data":{"id":1}}`},
		{"sender.update_subscriber", http.MethodPatch, "/subscribers/1", map[string]any{"identifier": "1", "firstname": "Ada"}, `{"success":true,"data":{"id":1}}`},
		{"sender.add_subscribers_to_group", http.MethodPost, "/subscribers/groups/2", map[string]any{"groupId": "2", "subscribers": []any{"a@example.com"}}, `{"success":true}`},
		{"sender.remove_subscribers_from_group", http.MethodDelete, "/subscribers/groups/2", map[string]any{"groupId": "2", "subscribers": []any{"a@example.com"}}, `{"success":true}`},
		{"sender.list_groups", http.MethodGet, "/groups", nil, `{"data":[{"id":2}]}`},
		{"sender.get_group", http.MethodGet, "/groups/2", map[string]any{"id": "2"}, `{"data":{"id":2}}`},
		{"sender.list_fields", http.MethodGet, "/fields", nil, `{"data":[]}`},
		{"sender.create_field", http.MethodPost, "/fields", map[string]any{"title": "Age", "type": "number"}, `{"success":true,"data":{"id":3}}`},
		{"sender.list_campaigns", http.MethodGet, "/campaigns?status=active", map[string]any{"status": "active"}, `{"data":[]}`},
		{"sender.get_campaign", http.MethodGet, "/campaigns/4", map[string]any{"id": "4"}, `{"data":{"id":4}}`},
		{"sender.list_workflows", http.MethodGet, "/workflows", nil, `{"data":[]}`},
		{"sender.get_workflow", http.MethodGet, "/workflows/5", map[string]any{"id": "5"}, `{"data":{"id":5}}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSenderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer sender-secret" {
					t.Errorf("authorization = %q", got)
				}
				if r.Method == http.MethodPost || r.Method == http.MethodPatch {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: senderTestCredentials, Input: tc.input,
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

func TestSenderValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSenderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sender-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sender.list_groups", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sender.get_group", Credentials: senderTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sender.list_groups", Credentials: senderTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sender-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sender.unknown", Credentials: senderTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSenderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sender.list_groups", Credentials: senderTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
