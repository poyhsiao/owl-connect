package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const vercelTestCredentials = `{"apiKey":"vercel-secret","teamId":"team_1"}`

func newVercelTestExecutor(t *testing.T, handler http.HandlerFunc) *vercelExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVercelExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func vercelCatalogActionIDs(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../../catalog/vercel.json")
	if err != nil {
		t.Fatalf("read vercel catalog: %v", err)
	}
	var catalog struct {
		Actions []struct {
			ID string `json:"id"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("decode vercel catalog: %v", err)
	}
	ids := make([]string, 0, len(catalog.Actions))
	for _, action := range catalog.Actions {
		ids = append(ids, action.ID)
	}
	return ids
}

func vercelTestInput() map[string]any {
	return map[string]any{
		"idOrName": "p1", "idOrUrl": "d1", "deploymentId": "d1", "projectId": "p1", "id": "x1", "domain": "example.com",
		"fileId": "f1", "integrationConfigurationId": "ic1", "resourceId": "r1", "action": "ready",
		"name": "demo", "url": "https://example.com/hook", "events": []any{"deployment.ready"},
		"key": "API_KEY", "value": "secret", "type": "encrypted", "target": []any{"production"},
		"gitProvider": "github", "files": []any{map[string]any{"file": "a.txt", "data": "aGVsbG8="}},
		"fileUrl": "https://example.com/a.txt", "alias": "example.com", "description": "rollback",
		"status": "succeeded", "teamId": "team_1",
	}
}

func TestVercelAllCatalogActions(t *testing.T) {
	t.Parallel()

	ids := vercelCatalogActionIDs(t)
	if len(ids) != 39 {
		t.Fatalf("vercel catalog action count = %d, want 39", len(ids))
	}
	executor := newVercelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer vercel-secret" {
			t.Errorf("Authorization = %q", got)
		}
		if !strings.HasPrefix(r.URL.Path, "/v") {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"id":"x1","data":[]}`))
	})

	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: id, Credentials: vercelTestCredentials, Input: vercelTestInput(),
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

func TestVercelMainActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, wantQuery string
		input                           map[string]any
	}{
		{action: "vercel.get_auth_user", method: http.MethodGet, path: "/v2/user"},
		{action: "vercel.list_projects", method: http.MethodGet, path: "/v10/projects", wantQuery: "teamId=team_1"},
		{action: "vercel.create_project", method: http.MethodPost, path: "/v11/projects", wantQuery: "teamId=team_1",
			input: map[string]any{"name": "demo"}},
		{action: "vercel.delete_webhook", method: http.MethodDelete, path: "/v1/webhooks/w1",
			input: map[string]any{"id": "w1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newVercelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if tc.wantQuery != "" && !strings.Contains(r.URL.RawQuery, tc.wantQuery) {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = w.Write([]byte(`{"user":{"id":"u1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: vercelTestCredentials, Input: tc.input,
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

func TestVercelValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVercelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid vercel-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vercel.get_auth_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vercel.create_project", Credentials: vercelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vercel.get_project", Credentials: vercelTestCredentials,
		Input: map[string]any{"idOrName": "p1", "teamId": "t1", "slug": "s1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vercel.unknown", Credentials: vercelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vercel.get_auth_user", Credentials: vercelTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "vercel-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newVercelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vercel.get_auth_user", Credentials: vercelTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
