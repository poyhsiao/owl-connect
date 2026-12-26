package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestLabelStudioExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, authorization, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(raw)}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/api/current-user/whoami":
			_, _ = io.WriteString(w, `{"id":1,"email":"a@example.com"}`)
		case r.URL.Path == "/api/projects/" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"count":1,"next":null,"results":[{"id":1,"title":"P"}]}`)
		case r.URL.Path == "/api/projects/" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":2,"title":"New"}`)
		case strings.HasPrefix(r.URL.Path, "/api/projects/"):
			_, _ = io.WriteString(w, `{"id":1,"title":"P"}`)
		case r.URL.Path == "/api/tasks/" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"count":1,"results":[{"id":10}]}`)
		case r.URL.Path == "/api/tasks/" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":11,"data":{"text":"hi"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail":"missing"}`)
		}
	})
	executor := NewLabelStudioExecutor()
	executor.client = server.Client()
	executor.AllowPrivateNetwork = true
	credentials := `{"apiKey":"ls-secret","baseUrl":"` + server.URL + `"}`

	for _, tc := range []struct {
		action, method, path, query, wantKey string
		input                                map[string]any
	}{
		{"label_studio.get_current_user", http.MethodGet, "/api/current-user/whoami", "", "user", nil},
		{"label_studio.list_projects", http.MethodGet, "/api/projects/", "page=1&page_size=10", "projects", map[string]any{"page": float64(1), "pageSize": float64(10)}},
		{"label_studio.get_project", http.MethodGet, "/api/projects/1/", "", "project", map[string]any{"projectId": float64(1)}},
		{"label_studio.create_project", http.MethodPost, "/api/projects/", "", "project", map[string]any{"title": "New"}},
		{"label_studio.list_tasks", http.MethodGet, "/api/tasks/", "page=2&project=1", "tasks", map[string]any{"page": float64(2), "project": float64(1)}},
		{"label_studio.create_task", http.MethodPost, "/api/tasks/", "", "task", map[string]any{"data": map[string]any{"text": "hi"}}},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != tc.path || last.query != tc.query || last.authorization != "Token ls-secret" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if out.(map[string]any)[tc.wantKey] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}
	var created map[string]any
	_ = json.Unmarshal([]byte(last.body), &created)
	if created["data"] == nil {
		t.Fatalf("create_task body = %s", last.body)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"label_studio.get_project", map[string]any{"projectId": "bad"}},
		{"label_studio.create_project", nil},
		{"label_studio.create_task", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "label_studio.list_projects"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	publicOnly := NewLabelStudioExecutor()
	publicOnly.AllowPrivateNetwork = false
	_, err = publicOnly.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "label_studio.list_projects", Credentials: `{"apiKey":"ls-secret","baseUrl":"https://127.0.0.1"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "label_studio.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"bad ls-secret"}`)
	})
	executor.client = errorServer.Client()
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "label_studio.list_projects",
		Credentials: `{"apiKey":"ls-secret","baseUrl":"` + errorServer.URL + `"}`,
	})
	if err == nil || strings.Contains(err.Error(), "ls-secret") {
		t.Fatalf("expected redacted error, got %v", err)
	}
}
