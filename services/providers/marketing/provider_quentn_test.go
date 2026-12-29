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

const quentnTestCredentials = `{"apiKey":"quentn-secret","systemId":"my-system","serverId":"server"}`

func newQuentnTestExecutor(t *testing.T, handler http.HandlerFunc) *quentnExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQuentnExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/public/api/V1"
	return executor
}

func TestQuentnActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
	}{
		{action: "quentn.list_users", wantPath: "/public/api/V1/users"},
		{action: "quentn.get_user", input: map[string]any{"user_id": 3}, wantPath: "/public/api/V1/user/3"},
		{action: "quentn.get_contact_by_id", input: map[string]any{"contact_id": 7}, wantPath: "/public/api/V1/contact/7"},
		{action: "quentn.find_contacts_by_email", input: map[string]any{"email": "a@example.com"}, wantPath: "/public/api/V1/contact/a%40example.com"},
		{action: "quentn.create_contact", input: map[string]any{"contact": map[string]any{"email": "a@example.com"}}, wantMethod: http.MethodPost, wantPath: "/public/api/V1/contact"},
		{action: "quentn.update_contact", input: map[string]any{"contact_id": 7, "updates": map[string]any{"name": "Ada"}}, wantMethod: http.MethodPut, wantPath: "/public/api/V1/contact/7"},
		{action: "quentn.delete_contact", input: map[string]any{"contact_id": 7}, wantMethod: http.MethodDelete, wantPath: "/public/api/V1/contact/7"},
		{action: "quentn.list_terms", wantPath: "/public/api/V1/terms"},
		{action: "quentn.get_term", input: map[string]any{"term_id": 4}, wantPath: "/public/api/V1/terms/4"},
		{action: "quentn.create_term", input: map[string]any{"name": "VIP"}, wantMethod: http.MethodPost, wantPath: "/public/api/V1/terms"},
		{action: "quentn.update_term", input: map[string]any{"term_id": 4, "name": "VIP2"}, wantMethod: http.MethodPut, wantPath: "/public/api/V1/terms/4"},
		{action: "quentn.delete_term", input: map[string]any{"term_id": 4}, wantMethod: http.MethodDelete, wantPath: "/public/api/V1/terms/4"},
		{action: "quentn.list_contact_terms", input: map[string]any{"contact_id": 7}, wantPath: "/public/api/V1/contact/7/terms"},
		{action: "quentn.set_contact_terms", input: map[string]any{"contact_id": 7, "term_ids": []any{1, 2}}, wantMethod: http.MethodPut, wantPath: "/public/api/V1/contact/7/terms"},
		{action: "quentn.remove_contact_terms", input: map[string]any{"contact_id": 7, "term_ids": []any{1, 2}}, wantMethod: http.MethodDelete, wantPath: "/public/api/V1/contact/7/terms"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newQuentnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer quentn-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "quentn.set_contact_terms" {
					var ids []int
					if err := json.NewDecoder(r.Body).Decode(&ids); err != nil || len(ids) != 2 {
						t.Errorf("term ids body = %v, err = %v", ids, err)
					}
				}
				if tc.action == "quentn.remove_contact_terms" {
					if got := r.URL.Query().Get("ids"); got != "1|2" {
						t.Errorf("ids = %q, want 1|2", got)
					}
				}
				switch {
				case strings.HasSuffix(tc.wantPath, "/users"):
					_, _ = w.Write([]byte(`{"data":[{"id":1,"name":"Ada"}],"success":true}`))
				case strings.HasSuffix(tc.wantPath, "/terms") && method == http.MethodGet:
					_, _ = w.Write([]byte(`[{"id":1,"name":"VIP"}]`))
				case strings.Contains(tc.wantPath, "/contact/a%40example.com"):
					_, _ = w.Write([]byte(`[{"id":7,"email":"a@example.com"}]`))
				default:
					_, _ = w.Write([]byte(`{"id":7,"email":"a@example.com","success":true}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: quentnTestCredentials, Input: tc.input,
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

func TestQuentnValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQuentnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"quentn-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quentn.list_users", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quentn.list_users", Credentials: `{"apiKey":"quentn-secret","systemId":"BAD_ID","serverId":"server"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quentn.get_contact_by_id", Credentials: quentnTestCredentials, Input: map[string]any{"contact_id": 0}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quentn.create_contact", Credentials: quentnTestCredentials, Input: map[string]any{"contact": map[string]any{}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quentn.list_users", Credentials: quentnTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "quentn-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quentn.unknown", Credentials: quentnTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQuentnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quentn.list_users", Credentials: quentnTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
