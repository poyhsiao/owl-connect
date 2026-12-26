package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const respondIOTestCredentials = `{"apiKey":"respond-secret"}`

func newRespondIOTestExecutor(t *testing.T, handler http.HandlerFunc) *respondIOExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRespondIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRespondIOActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "respond_io.get_contact", input: map[string]any{"identifier": "id:12"}, wantPath: "/contact/id:12"},
		{action: "respond_io.create_contact", input: map[string]any{"identifier": "email:ada@example.com", "firstName": " Ada "}, wantMethod: http.MethodPost, wantPath: "/contact/email:ada@example.com", wantBody: map[string]any{"firstName": "Ada"}},
		{action: "respond_io.update_contact", input: map[string]any{"identifier": "email:ada@example.com", "lastName": "Lovelace"}, wantMethod: http.MethodPut, wantPath: "/contact/email:ada@example.com", wantBody: map[string]any{"lastName": "Lovelace"}},
		{action: "respond_io.delete_contact", input: map[string]any{"identifier": "id:12"}, wantMethod: http.MethodDelete, wantPath: "/contact/id:12"},
		{action: "respond_io.create_or_update_contact", input: map[string]any{"identifier": "phone:+15551234567", "firstName": "Ada"}, wantMethod: http.MethodPost, wantPath: "/contact/create_or_update/phone:+15551234567"},
		{action: "respond_io.list_contacts", input: map[string]any{"limit": float64(5), "search": "ada"}, wantMethod: http.MethodPost, wantPath: "/contact/list", wantQuery: map[string]string{"limit": "5"}, wantBody: map[string]any{"search": "ada"}},
		{action: "respond_io.add_contact_tags", input: map[string]any{"identifier": "id:12", "tags": []any{"vip", "lead"}}, wantMethod: http.MethodPost, wantPath: "/contact/id:12/tag", wantBody: map[string]any{"tags": []any{"vip", "lead"}}},
		{action: "respond_io.remove_contact_tags", input: map[string]any{"identifier": "id:12", "tags": []any{"vip"}}, wantMethod: http.MethodDelete, wantPath: "/contact/id:12/tag"},
		{action: "respond_io.assign_conversation", input: map[string]any{"identifier": "id:12", "assignee": "user-1"}, wantMethod: http.MethodPost, wantPath: "/contact/id:12/conversation/assignee", wantBody: map[string]any{"assignee": "user-1"}},
		{action: "respond_io.update_conversation_status", input: map[string]any{"identifier": "id:12", "status": "open"}, wantMethod: http.MethodPost, wantPath: "/contact/id:12/conversation/status", wantBody: map[string]any{"status": "open"}},
		{action: "respond_io.create_comment", input: map[string]any{"identifier": "id:12", "text": " hello "}, wantMethod: http.MethodPost, wantPath: "/contact/id:12/comment", wantBody: map[string]any{"text": "hello"}},
		{action: "respond_io.list_users", input: map[string]any{"cursorId": "c1"}, wantPath: "/space/user", wantQuery: map[string]string{"cursorId": "c1"}},
		{action: "respond_io.list_channels", wantPath: "/space/channel"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRespondIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer respond-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if fmt.Sprint(body[key]) != fmt.Sprint(want) {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"items":[],"pagination":{}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: respondIOTestCredentials, Input: tc.input,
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

func TestRespondIOValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRespondIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"respond-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "respond_io.list_users", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "respond_io.get_contact", Credentials: respondIOTestCredentials, Input: map[string]any{"identifier": "bad"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "respond_io.create_contact", Credentials: respondIOTestCredentials, Input: map[string]any{"identifier": "id:12"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "respond_io.update_contact", Credentials: respondIOTestCredentials, Input: map[string]any{"identifier": "id:12"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "respond_io.list_users", Credentials: respondIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "respond-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "respond_io.unknown", Credentials: respondIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
