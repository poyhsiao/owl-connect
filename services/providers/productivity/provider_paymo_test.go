package productivity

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

const paymoTestCredentials = `{"apiKey":"paymo-secret"}`

func newPaymoTestExecutor(t *testing.T, handler http.HandlerFunc) *paymoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPaymoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPaymoActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		wantBody             map[string]any
	}{
		{"paymo.get_current_user", http.MethodGet, "/me", nil, nil},
		{"paymo.list_clients", http.MethodGet, "/clients?where=active", map[string]any{"where": "active"}, nil},
		{"paymo.get_client", http.MethodGet, "/clients/7", map[string]any{"id": 7}, nil},
		{"paymo.create_client", http.MethodPost, "/clients", map[string]any{"data": map[string]any{"name": "Ada"}}, map[string]any{"name": "Ada"}},
		{"paymo.update_client", http.MethodPut, "/clients/7", map[string]any{"id": 7, "data": map[string]any{"name": "Bob"}}, map[string]any{"name": "Bob"}},
		{"paymo.delete_client", http.MethodDelete, "/clients/7", map[string]any{"id": 7}, nil},
		{"paymo.list_projects", http.MethodGet, "/projects", nil, nil},
		{"paymo.get_project", http.MethodGet, "/projects/7", map[string]any{"id": 7}, nil},
		{"paymo.create_project", http.MethodPost, "/projects", map[string]any{"data": map[string]any{"name": "P"}}, map[string]any{"name": "P"}},
		{"paymo.update_project", http.MethodPut, "/projects/7", map[string]any{"id": 7, "data": map[string]any{"name": "P2"}}, map[string]any{"name": "P2"}},
		{"paymo.delete_project", http.MethodDelete, "/projects/7", map[string]any{"id": 7}, nil},
		{"paymo.list_tasks", http.MethodGet, "/tasks", nil, nil},
		{"paymo.get_task", http.MethodGet, "/tasks/7", map[string]any{"id": 7}, nil},
		{"paymo.create_task", http.MethodPost, "/tasks", map[string]any{"data": map[string]any{"name": "T"}}, map[string]any{"name": "T"}},
		{"paymo.update_task", http.MethodPut, "/tasks/7", map[string]any{"id": 7, "data": map[string]any{"name": "T2"}}, map[string]any{"name": "T2"}},
		{"paymo.delete_task", http.MethodDelete, "/tasks/7", map[string]any{"id": 7}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPaymoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				want := "Basic " + base64.StdEncoding.EncodeToString([]byte("paymo-secret:x"))
				if got := r.Header.Get("Authorization"); got != want {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for k, v := range tc.wantBody {
						if body[k] != v {
							t.Errorf("body[%s] = %v, want %v", k, body[k], v)
						}
					}
				}
				_, _ = w.Write([]byte(`{"id":7}`))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: paymoTestCredentials, Input: tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
		})
	}
}

func TestPaymoValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPaymoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"paymo-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paymo.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paymo.get_client", Credentials: paymoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paymo.get_current_user", Credentials: paymoTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "paymo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paymo.unknown", Credentials: paymoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
