package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tickTestCredentials = `{"apiKey":"tick-secret","subscriptionId":"12345","email":"ada@example.com"}`

func newTickTestExecutor(t *testing.T, handler http.HandlerFunc) *tickExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTickExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTickActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "tick.list_clients", input: map[string]any{"includeAll": true, "page": float64(2)}, wantPath: "/clients/all.json", wantQuery: map[string]string{"page": "2"}},
		{action: "tick.list_projects", input: map[string]any{"closed": true}, wantPath: "/projects/closed.json"},
		{action: "tick.list_tasks", input: map[string]any{"projectId": float64(7)}, wantPath: "/projects/7/tasks.json"},
		{action: "tick.list_users", input: map[string]any{"deleted": true}, wantPath: "/users/deleted.json"},
		{action: "tick.list_entries", input: map[string]any{"updatedAt": "2026-01-01", "billable": true}, wantPath: "/entries.json", wantQuery: map[string]string{"updated_at": "2026-01-01", "billable": "true"}},
		{action: "tick.get_entry", input: map[string]any{"entryId": float64(9)}, wantPath: "/entries/9.json"},
		{action: "tick.create_entry", input: map[string]any{"date": "2026-01-01", "hours": float64(1.5), "taskId": float64(7)}, wantMethod: http.MethodPost, wantPath: "/entries.json", wantBody: map[string]any{"date": "2026-01-01", "hours": 1.5, "task_id": float64(7)}},
		{action: "tick.update_entry", input: map[string]any{"entryId": float64(9), "notes": "updated"}, wantMethod: http.MethodPut, wantPath: "/entries/9.json", wantBody: map[string]any{"notes": "updated"}},
		{action: "tick.delete_entry", input: map[string]any{"entryId": float64(9)}, wantMethod: http.MethodDelete, wantPath: "/entries/9.json"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTickTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Token token=tick-secret" {
					t.Errorf("authorization = %q", got)
				}
				if got := r.Header.Get("User-Agent"); got != "oomol-connect (ada@example.com)" {
					t.Errorf("user-agent = %q", got)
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
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"results":[{"id":9}],"id":9}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tickTestCredentials, Input: tc.input,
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

func TestTickValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTickTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"tick-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tick.list_clients", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tick.list_clients", Credentials: `{"apiKey":"tick-secret","subscriptionId":"abc","email":"ada@example.com"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tick.list_entries", Credentials: tickTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tick.update_entry", Credentials: tickTestCredentials, Input: map[string]any{"entryId": float64(9)}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tick.list_clients", Credentials: tickTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tick-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tick.unknown", Credentials: tickTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
