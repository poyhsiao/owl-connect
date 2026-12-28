package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newVidaTestExecutor(t *testing.T, handler http.HandlerFunc) *vidaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVidaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func vidaExecute(executor *vidaExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

func TestVidaActions(t *testing.T) {
	t.Parallel()
	var paths []string
	var token, target string
	executor := newVidaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		token, target = r.URL.Query().Get("token"), r.URL.Query().Get("targetAccountId")
		_, _ = w.Write([]byte(`{"id":7,"state":"done"}`))
	})

	out, err := vidaExecute(executor, "vida.get_account", map[string]any{"targetAccountId": float64(9)}, `{"apiKey":"vida-secret"}`)
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if token != "vida-secret" || target != "9" || paths[0] != "/api/v2/account" {
		t.Fatalf("request = %v token=%s target=%s", paths, token, target)
	}
	if out.(map[string]any)["state"] != "done" {
		t.Fatalf("out = %#v", out)
	}

	for _, tc := range []struct {
		action   string
		input    map[string]any
		wantPath string
	}{
		{"vida.get_daily_counts", nil, "/api/v2/tasks/dailyCounts"},
		{"vida.get_task", map[string]any{"taskId": "task-1"}, "/api/v2/tasks/task-1"},
		{"vida.get_task_statistics", nil, "/api/v2/tasks/stats"},
		{"vida.list_tasks", map[string]any{"limit": float64(5), "sort": "created"}, "/api/v2/tasks"},
	} {
		if _, err := vidaExecute(executor, tc.action, tc.input, `{"apiKey":"vida-secret"}`); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if paths[len(paths)-1] != tc.wantPath {
			t.Fatalf("%s path = %s, want %s", tc.action, paths[len(paths)-1], tc.wantPath)
		}
	}
}

func TestVidaValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newVidaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad token vida-secret"}`))
	})

	_, err := vidaExecute(executor, "vida.get_task", nil, `{"apiKey":"vida-secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = vidaExecute(executor, "vida.get_account", nil, `{}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = vidaExecute(executor, "vida.get_account", nil, `{"apiKey":"vida-secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "vida-secret") {
		t.Fatalf("credential leaked in %v", err)
	}
}
