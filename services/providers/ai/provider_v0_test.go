package ai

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

const v0TestCredentials = `{"apiKey":"v0-secret"}`

func newV0TestExecutor(t *testing.T, handler http.HandlerFunc) *v0Executor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewV0Executor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func v0CatalogActionIDs(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../../catalog/v0.json")
	if err != nil {
		t.Fatalf("read v0 catalog: %v", err)
	}
	var catalog struct {
		Actions []struct {
			ID string `json:"id"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("decode v0 catalog: %v", err)
	}
	ids := make([]string, 0, len(catalog.Actions))
	for _, action := range catalog.Actions {
		ids = append(ids, action.ID)
	}
	return ids
}

func v0TestInput() map[string]any {
	return map[string]any{
		"chatId": "c1", "projectId": "p1", "versionId": "v1", "deploymentId": "d1",
		"hookId": "h1", "messageId": "m1", "environmentVariableId": "e1",
		"message": "hello", "name": "demo", "url": "https://example.com/hook", "type": "blank",
		"events": []any{"deployment.ready"}, "environmentVariables": map[string]any{"KEY": "VAL"},
		"environmentVariableIds": []any{"e1"},
	}
}

func TestV0AllCatalogActions(t *testing.T) {
	t.Parallel()

	ids := v0CatalogActionIDs(t)
	if len(ids) != 45 {
		t.Fatalf("v0 catalog action count = %d, want 45", len(ids))
	}
	executor := newV0TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer v0-secret" {
			t.Errorf("Authorization = %q", got)
		}
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":{"id":"x1"},"pagination":{"hasMore":false}}`))
	})

	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: id, Credentials: v0TestCredentials, Input: v0TestInput(),
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok || len(result) == 0 {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestV0MainActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, wantKey, response string
	}{
		{action: "v0.get_user", method: http.MethodGet, path: "/v1/user", wantKey: "user", response: `{"data":{"id":"u1","name":"Ada"}}`},
		{action: "v0.find_projects", method: http.MethodGet, path: "/v1/projects", wantKey: "projects", response: `{"data":[{"id":"p1"}]}`},
		{action: "v0.create_chat", method: http.MethodPost, path: "/v1/chats", wantKey: "chat", response: `{"data":{"id":"c1"}}`},
		{action: "v0.get_version", method: http.MethodGet, path: "/v1/chats/c1/versions/v1", wantKey: "version", response: `{"data":{"id":"v1"}}`},
		{action: "v0.delete_hook", method: http.MethodDelete, path: "/v1/hooks/h1", wantKey: "deletedHook", response: `{"data":{"id":"h1","deleted":true}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newV0TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: v0TestCredentials, Input: v0TestInput(),
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestV0ValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newV0TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid v0-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v0.get_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v0.create_chat", Credentials: v0TestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v0.get_project", Credentials: v0TestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v0.unknown", Credentials: v0TestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v0.get_user", Credentials: v0TestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "v0-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newV0TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v0.get_user", Credentials: v0TestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
