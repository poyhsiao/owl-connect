package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dartTestCredentials = `{"apiKey":"dart-secret"}`

func newDartTestExecutor(t *testing.T, handler http.HandlerFunc) *dartExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDartExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDartListTasksAndConfig(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	var gotAuth string
	executor := newDartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config" {
			_, _ = io.WriteString(w, `{"features":["tasks"]}`)
			return
		}
		if r.URL.Path != "/tasks/list" || r.Method != http.MethodGet {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		gotQuery, gotAuth = r.URL.Query(), r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"tasks":[{"id":"t1"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "dart.get_config",
		Credentials: dartTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_config: %v", err)
	}
	if out.(map[string]any)["features"] == nil {
		t.Errorf("config = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "dart.list_tasks",
		Input:       map[string]any{"title": "alpha", "status": []any{"open", "doing"}, "limit": float64(10)},
		Credentials: dartTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_tasks: %v", err)
	}
	if gotAuth != "Bearer dart-secret" || gotQuery.Get("title") != "alpha" || gotQuery.Get("status") != "open,doing" || gotQuery.Get("limit") != "10" {
		t.Errorf("auth=%q query=%v", gotAuth, gotQuery)
	}
}

func TestDartTaskCRUD(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotBody map[string]any
	executor := newDartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"id":"t1"}`)
	})

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"dart.create_task", http.MethodPost, "/tasks", map[string]any{"item": map[string]any{"title": "new"}}},
		{"dart.update_task", http.MethodPut, "/tasks/t1", map[string]any{"item": map[string]any{"id": "t1", "title": "upd"}}},
		{"dart.get_task", http.MethodGet, "/tasks/t1", map[string]any{"id": "t1"}},
		{"dart.delete_task", http.MethodDelete, "/tasks/t1", map[string]any{"id": "t1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: dartTestCredentials,
			}); err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path {
				t.Errorf("request = %s %s, want %s %s", gotMethod, gotPath, tc.method, tc.path)
			}
			if tc.action == "dart.update_task" && gotBody["item"] == nil {
				t.Errorf("body = %#v", gotBody)
			}
		})
	}
}

func TestDartErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newDartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"detail":"dart-secret invalid"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dart.get_task", Input: map[string]any{}, Credentials: dartTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dart.get_config", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dart.unknown", Credentials: dartTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dart.get_config", Credentials: dartTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "dart-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
