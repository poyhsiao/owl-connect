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

const sevdeskTestCredentials = `{"apiKey":"sevdesk-secret"}`

func newSevdeskTestExecutor(t *testing.T, handler http.HandlerFunc) *sevdeskExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSevdeskExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSevdeskActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		response   string
	}{
		{"sevdesk.list_contacts", map[string]any{"depth": "1", "limit": 10, "embed": []any{"category"}}, http.MethodGet, "/Contact", nil, `{"objects":[{"id":1}],"total":"1"}`},
		{"sevdesk.get_contact", map[string]any{"contactId": 42}, http.MethodGet, "/Contact/42", nil, `{"objects":[{"id":42,"name":"Owl"}]}`},
		{"sevdesk.create_contact", map[string]any{"category": "C", "name": "Owl", "contactId": 99}, http.MethodPost, "/Contact", map[string]any{"name": "Owl", "category": "C"}, `{"id":7,"name":"Owl"}`},
		{"sevdesk.update_contact", map[string]any{"contactId": 42, "name": "New"}, http.MethodPut, "/Contact/42", map[string]any{"name": "New"}, `{"id":42,"name":"New"}`},
		{"sevdesk.delete_contact", map[string]any{"contactId": 42}, http.MethodDelete, "/Contact/42", nil, ``},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSevdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "sevdesk-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "sevdesk.list_contacts" {
					if r.URL.Query().Get("depth") != "1" || r.URL.Query().Get("limit") != "10" || r.URL.Query().Get("embed") != "category" {
						t.Errorf("query = %v", r.URL.Query())
					}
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
					if tc.action == "sevdesk.create_contact" {
						if _, ok := body["contactId"]; ok {
							t.Errorf("create body must omit contactId")
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sevdeskTestCredentials, Input: tc.input,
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

func TestSevdeskValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSevdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sevdesk-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sevdesk.list_contacts", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sevdesk.get_contact", Credentials: sevdeskTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sevdesk.create_contact", Credentials: sevdeskTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sevdesk.list_contacts", Credentials: sevdeskTestCredentials, Input: map[string]any{"depth": "9"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sevdesk.list_contacts", Credentials: sevdeskTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sevdesk-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sevdesk.unknown", Credentials: sevdeskTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSevdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sevdesk.list_contacts", Credentials: sevdeskTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
