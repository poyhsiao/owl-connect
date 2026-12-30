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

func newEasy8TestExecutor(t *testing.T, handler http.HandlerFunc) (*easy8Executor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEasy8Executor()
	executor.client = server.Client()

	return executor, server.URL
}

func easy8TestCredential(serverURL string) string {
	return `{"apiKey":"s3cr3t-key","baseUrl":"` + serverURL + `"}`
}

func TestEasy8Actions(t *testing.T) {
	t.Parallel()

	var apiKeyHeader string
	var bodies map[string]map[string]any
	var listQuery url.Values
	executor, serverURL := newEasy8TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKeyHeader = r.Header.Get("x-redmine-api-key")
		if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPut) {
			if bodies == nil {
				bodies = map[string]map[string]any{}
			}
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		if r.URL.Path == "/projects.json" && r.Method == http.MethodGet {
			listQuery = r.URL.Query()
		}
		switch {
		case r.URL.Path == "/projects.json" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"projects":[{"id":1,"name":"P"}],"total_count":1,"offset":0,"limit":25}`)
		case r.URL.Path == "/issues.json" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"issues":[{"id":2,"subject":"S"}],"total_count":1,"offset":0,"limit":25}`)
		case strings.HasPrefix(r.URL.Path, "/projects/") && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"project":{"id":1,"name":"P"}}`)
		case strings.HasPrefix(r.URL.Path, "/issues/") && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"issue":{"id":2,"subject":"S"}}`)
		case r.URL.Path == "/projects.json" || r.URL.Path == "/issues.json" || r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"project":{"id":1},"issue":{"id":2}}`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"errors":["not found"]}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"easy8.list_projects", map[string]any{"query": "alpha", "limit": 10, "offset": 2}},
		{"easy8.list_issues", map[string]any{"query": "bug"}},
		{"easy8.get_project", map[string]any{"projectId": 1}},
		{"easy8.create_project", map[string]any{"name": "New", "authorId": 3, "planned": true, "tags": []any{"a", "b"}}},
		{"easy8.update_project", map[string]any{"projectId": 1, "name": "Renamed"}},
		{"easy8.get_issue", map[string]any{"issueId": 2}},
		{"easy8.create_issue", map[string]any{"subject": "Subject", "projectId": 1, "trackerId": 2, "statusId": 1, "priorityId": 1, "authorId": 1, "assigneeId": 5}},
		{"easy8.update_issue", map[string]any{"issueId": 2, "notes": "updated"}},
		{"easy8.delete_issue", map[string]any{"issueId": 2}},
	}
	credentials := easy8TestCredential(serverURL)
	for _, tc := range cases {
		result, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: credentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if apiKeyHeader != "s3cr3t-key" {
		t.Fatalf("api key header = %q", apiKeyHeader)
	}
	if listQuery.Get("easy_query_q") != "alpha" || listQuery.Get("set_filter") != "true" {
		t.Fatalf("list query = %v", listQuery)
	}
	created := bodies["POST /projects.json"]["project"].(map[string]any)
	if created["name"] != "New" || created["is_planned"] != true || created["tag_list"] != "a,b" {
		t.Fatalf("create project body = %v", created)
	}
	issue := bodies["POST /issues.json"]["issue"].(map[string]any)
	if issue["assigned_to_id"] != float64(5) {
		t.Fatalf("issue body = %v", issue)
	}
}

func TestEasy8ValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor, serverURL := newEasy8TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/projects.json" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"s3cr3t-key rejected"}`)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})

	credentials := easy8TestCredential(serverURL)
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`, `{"apiKey":"k","baseUrl":"ftp://example.easy8.com"}`, `{"apiKey":"k","baseUrl":"https://example.easy8.com/subpath"}`} {
		_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
			ActionID: "easy8.list_projects", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "easy8.get_project", Credentials: credentials, Input: map[string]any{"projectId": 0},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "easy8.update_project", Credentials: credentials, Input: map[string]any{"projectId": 1},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "easy8.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "easy8.list_projects", Credentials: easy8TestCredential(serverURL),
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("API key was not redacted from error: %v", err)
	}

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "easy8.get_issue", Credentials: easy8TestCredential(serverURL), Input: map[string]any{"issueId": 1},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)
}

func TestEasy8Proxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-redmine-api-key") != "s3cr3t-key" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewEasy8Proxy()

	response, err := proxy.Proxy(allowPrivateTestContext(providertest.ProxyTestContext(t)), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/projects.json",
		Credentials: easy8TestCredential(strings.Replace(server.URL, "127.0.0.1", "localhost", 1)),
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
