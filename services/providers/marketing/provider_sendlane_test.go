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

const sendlaneTestCredentials = `{"apiKey":"sendlane-secret"}`

func newSendlaneTestExecutor(t *testing.T, handler http.HandlerFunc) *sendlaneExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSendlaneExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSendlaneActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"sendlane.list_lists", http.MethodGet, "/lists?limit=10", map[string]any{"limit": 10}},
		{"sendlane.get_list", http.MethodGet, "/lists/L1", map[string]any{"listId": "L1"}},
		{"sendlane.create_list", http.MethodPost, "/lists", map[string]any{"name": "VIP"}},
		{"sendlane.update_list", http.MethodPut, "/lists/L1", map[string]any{"listId": "L1", "name": "VIP2"}},
		{"sendlane.delete_list", http.MethodDelete, "/lists/L1", map[string]any{"listId": "L1"}},
		{"sendlane.list_tags", http.MethodGet, "/tags", nil},
		{"sendlane.get_tag", http.MethodGet, "/tags/T1", map[string]any{"tagId": "T1"}},
		{"sendlane.create_tag", http.MethodPost, "/tags", map[string]any{"name": "lead"}},
		{"sendlane.update_tag", http.MethodPatch, "/tags/T1", map[string]any{"tagId": "T1", "name": "lead2"}},
		{"sendlane.delete_tag", http.MethodDelete, "/tags/T1", map[string]any{"tagId": "T1"}},
		{"sendlane.list_campaigns", http.MethodGet, "/campaigns", nil},
		{"sendlane.get_campaign", http.MethodGet, "/campaigns/C1", map[string]any{"campaignId": "C1"}},
		{"sendlane.list_custom_fields", http.MethodGet, "/custom-fields?page=2", map[string]any{"page": 2}},
		{"sendlane.get_custom_field", http.MethodGet, "/custom-fields/F1", map[string]any{"customFieldId": "F1"}},
		{"sendlane.create_custom_field", http.MethodPost, "/custom-fields", map[string]any{"name": "Age", "type": "number"}},
		{"sendlane.update_custom_field", http.MethodPatch, "/custom-fields/F1", map[string]any{"customFieldId": "F1", "name": "Age2"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSendlaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer sendlane-secret" {
					t.Errorf("authorization = %q", got)
				}
				if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sendlaneTestCredentials, Input: tc.input,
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

func TestSendlaneValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSendlaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sendlane-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendlane.list_lists", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendlane.get_list", Credentials: sendlaneTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendlane.list_lists", Credentials: sendlaneTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sendlane-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendlane.unknown", Credentials: sendlaneTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSendlaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendlane.list_lists", Credentials: sendlaneTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
