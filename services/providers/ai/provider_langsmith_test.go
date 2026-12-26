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

func TestLangsmithExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, apiKey, tenant, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Api-Key"), r.Header.Get("X-Tenant-Id"), string(raw)}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/workspaces":
			_, _ = io.WriteString(w, `[{"id":"w1","name":"Default"}]`)
		case r.URL.Path == "/api/v1/sessions" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"id":"p1","name":"Proj"}]`)
		case r.URL.Path == "/api/v1/sessions" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"p2","name":"New"}`)
		case strings.HasPrefix(r.URL.Path, "/api/v1/sessions/"):
			_, _ = io.WriteString(w, `{"id":"p1","name":"Proj"}`)
		case r.URL.Path == "/api/v1/datasets" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"id":"d1","name":"Data"}]`)
		case r.URL.Path == "/api/v1/datasets" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"d2","name":"New"}`)
		case strings.HasPrefix(r.URL.Path, "/api/v1/datasets/"):
			_, _ = io.WriteString(w, `{"id":"d1","name":"Data"}`)
		case r.URL.Path == "/api/v1/examples" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"id":"e1","inputs":{"q":"hi"}}]`)
		case r.URL.Path == "/api/v1/examples" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"e2","inputs":{"q":"hi"}}`)
		case strings.HasPrefix(r.URL.Path, "/api/v1/examples/"):
			_, _ = io.WriteString(w, `{"id":"e1","inputs":{"q":"hi"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail":"missing"}`)
		}
	})
	executor := NewLangsmithExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"ls-secret","region":"us","workspaceId":"w1"}`

	for _, tc := range []struct {
		action, method, path, query, key string
		input                            map[string]any
	}{
		{"langsmith.list_workspaces", http.MethodGet, "/api/v1/workspaces", "", "workspaces", nil},
		{"langsmith.list_projects", http.MethodGet, "/api/v1/sessions", "limit=10", "projects", map[string]any{"limit": float64(10)}},
		{"langsmith.get_project", http.MethodGet, "/api/v1/sessions/p1", "", "project", map[string]any{"projectId": "p1"}},
		{"langsmith.create_project", http.MethodPost, "/api/v1/sessions", "upsert=true", "project", map[string]any{"name": "New", "upsert": true}},
		{"langsmith.list_datasets", http.MethodGet, "/api/v1/datasets", "name=Data", "datasets", map[string]any{"name": "Data"}},
		{"langsmith.get_dataset", http.MethodGet, "/api/v1/datasets/d1", "", "dataset", map[string]any{"datasetId": "d1"}},
		{"langsmith.create_dataset", http.MethodPost, "/api/v1/datasets", "", "dataset", map[string]any{"name": "New"}},
		{"langsmith.list_examples", http.MethodGet, "/api/v1/examples", "dataset=d1", "examples", map[string]any{"datasetId": "d1"}},
		{"langsmith.get_example", http.MethodGet, "/api/v1/examples/e1", "", "example", map[string]any{"exampleId": "e1"}},
		{"langsmith.create_example", http.MethodPost, "/api/v1/examples", "", "example", map[string]any{"datasetId": "d1", "inputs": map[string]any{"q": "hi"}}},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != tc.path || last.query != tc.query || last.apiKey != "ls-secret" || last.tenant != "w1" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}
	var exampleBody map[string]any
	_ = json.Unmarshal([]byte(last.body), &exampleBody)
	if exampleBody["dataset_id"] != "d1" {
		t.Fatalf("create_example body = %s", last.body)
	}

	for _, action := range []string{
		"langsmith.get_project", "langsmith.get_dataset", "langsmith.get_example",
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "langsmith.list_projects"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "langsmith.list_projects", Credentials: `{"apiKey":"ls-secret","region":"mars"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "langsmith.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"bad ls-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "langsmith.list_projects", Credentials: credentials,
	})
	if err == nil || strings.Contains(err.Error(), "ls-secret") {
		t.Fatalf("expected redacted error, got %v", err)
	}
}
