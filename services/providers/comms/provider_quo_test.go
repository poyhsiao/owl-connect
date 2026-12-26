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

const quoTestCredentials = `{"apiKey":"quo-secret"}`

func newQuoTestExecutor(t *testing.T, handler http.HandlerFunc) *quoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQuoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQuoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
	}{
		{action: "quo.list_phone_numbers", wantPath: "/v1/phone-numbers"},
		{action: "quo.get_phone_number", input: map[string]any{"phoneNumberId": "PN1"}, wantPath: "/v1/phone-numbers/PN1"},
		{action: "quo.list_users", input: map[string]any{"maxResults": 10}, wantPath: "/v1/users"},
		{action: "quo.get_user", input: map[string]any{"userId": "U1"}, wantPath: "/v1/users/U1"},
		{action: "quo.list_contacts", input: map[string]any{"externalIds": []any{"a", "b"}}, wantPath: "/v1/contacts"},
		{action: "quo.get_contact", input: map[string]any{"id": "C1"}, wantPath: "/v1/contacts/C1"},
		{action: "quo.create_contact", input: map[string]any{"firstName": "Ada"}, wantMethod: http.MethodPost, wantPath: "/v1/contacts", wantBody: map[string]any{"firstName": "Ada"}},
		{action: "quo.update_contact", input: map[string]any{"id": "C1", "firstName": "Bob"}, wantMethod: http.MethodPatch, wantPath: "/v1/contacts/C1", wantBody: map[string]any{"firstName": "Bob"}},
		{action: "quo.delete_contact", input: map[string]any{"id": "C1"}, wantMethod: http.MethodDelete, wantPath: "/v1/contacts/C1"},
		{action: "quo.list_messages", input: map[string]any{"phoneNumberId": "PN1", "participants": []any{"+15551112222"}}, wantPath: "/v1/messages"},
		{action: "quo.get_message", input: map[string]any{"id": "M1"}, wantPath: "/v1/messages/M1"},
		{action: "quo.send_text_message", input: map[string]any{"from": "+15551112222", "to": []any{"+15553334444"}, "body": "hi"}, wantMethod: http.MethodPost, wantPath: "/v1/messages", wantBody: map[string]any{"body": "hi"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newQuoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "quo-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
					if tc.action == "quo.update_contact" {
						if _, ok := body["id"]; ok {
							t.Errorf("update body must omit id")
						}
					}
				}
				if tc.action == "quo.list_messages" {
					if got := r.URL.Query()["participants"]; len(got) != 1 || got[0] != "+15551112222" {
						t.Errorf("participants = %v", got)
					}
				}
				_, _ = w.Write([]byte(`{"data":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: quoTestCredentials, Input: tc.input,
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

func TestQuoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQuoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"quo-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quo.list_users", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quo.get_contact", Credentials: quoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quo.list_messages", Credentials: quoTestCredentials, Input: map[string]any{"phoneNumberId": "PN1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quo.list_users", Credentials: quoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "quo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quo.unknown", Credentials: quoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQuoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quo.list_users", Credentials: quoTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
