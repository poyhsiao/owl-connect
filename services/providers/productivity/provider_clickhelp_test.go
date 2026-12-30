package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const clickhelpTestCredentials = `{"apiKey":"key","login":"login","portalUrl":"https://portal.clickhelp.co"}`

func clickhelpTestExecutor(t *testing.T, handler http.HandlerFunc) *clickhelpExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &clickhelpExecutor{client: server.Client(), baseURL: server.URL + "/api/v2/"}
}

func clickhelpExecute(executor *clickhelpExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestClickhelpRequests(t *testing.T) {
	t.Parallel()
	var method, path string
	var query url.Values
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.Query()
		raw, _ := io.ReadAll(r.Body)
		body = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		if user, pass, ok := r.BasicAuth(); !ok || user != "login" || pass != "key" {
			t.Errorf("basic auth = %q %q %v", user, pass, ok)
		}
		switch {
		case method == http.MethodGet && path == "/api/v2/projects":
			_, _ = w.Write([]byte(`[{"id":"p1"}]`))
		case method == http.MethodGet && path == "/api/v2/projects/p1":
			_, _ = w.Write([]byte(`{"id":"p1"}`))
		case method == http.MethodGet && path == "/api/v2/projects/p1/articles":
			_, _ = w.Write([]byte(`[{"id":"t1"}]`))
		case method == http.MethodGet && path == "/api/v2/projects/p1/articles/t1":
			_, _ = w.Write([]byte(`{"id":"t1"}`))
		case method == http.MethodPost && path == "/api/v2/projects/p1/articles":
			_, _ = w.Write([]byte(`{"id":"t2"}`))
		case method == http.MethodPatch && path == "/api/v2/projects/p1/articles/t1":
			_, _ = w.Write([]byte(`{"id":"t1","title":"Updated"}`))
		case method == http.MethodGet && path == "/api/v2/search":
			_, _ = w.Write([]byte(`[{"id":"t9"}]`))
		default:
			t.Errorf("request = %s %s", method, path)
		}
	})
	executor := &clickhelpExecutor{client: server.Client(), baseURL: server.URL + "/api/v2/"}

	out, err := clickhelpExecute(executor, "clickhelp.list_projects", map[string]any{"type": "Project", "parentId": "p0"}, clickhelpTestCredentials)
	if err != nil {
		t.Fatalf("list projects: %v", err)
	}
	if query.Get("types") != "Project" || query.Get("parentId") != "p0" || len(out.(map[string]any)["projects"].([]any)) != 1 {
		t.Fatalf("query = %v out = %#v", query, out)
	}

	if _, err = clickhelpExecute(executor, "clickhelp.get_project", map[string]any{"projectId": "p1"}, clickhelpTestCredentials); err != nil {
		t.Fatalf("get project: %v", err)
	}

	if _, err = clickhelpExecute(executor, "clickhelp.list_topics", map[string]any{"projectId": "p1", "query": "hello", "returnSnippets": true, "count": 5, "format": "md"}, clickhelpTestCredentials); err != nil {
		t.Fatalf("list topics: %v", err)
	}
	if query.Get("q") != "hello" || query.Get("isReturnSnippets") != "true" || query.Get("count") != "5" || query.Get("format") != "md" {
		t.Fatalf("query = %v", query)
	}

	if _, err = clickhelpExecute(executor, "clickhelp.get_topic", map[string]any{"projectId": "p1", "topicId": "t1", "format": "html"}, clickhelpTestCredentials); err != nil {
		t.Fatalf("get topic: %v", err)
	}
	if query.Get("format") != "html" {
		t.Fatalf("query = %v", query)
	}

	if _, err = clickhelpExecute(executor, "clickhelp.create_topic", map[string]any{
		"projectId": "p1", "topicId": "t2", "title": "Title", "body": "<p>x</p>", "showInToc": true, "indexKeywords": []any{"a"},
	}, clickhelpTestCredentials); err != nil {
		t.Fatalf("create topic: %v", err)
	}
	if body["id"] != "t2" || body["isShowInToc"] != true || body["title"] != "Title" {
		t.Fatalf("body = %#v", body)
	}

	if _, err = clickhelpExecute(executor, "clickhelp.update_topic", map[string]any{"projectId": "p1", "topicId": "t1", "title": "Updated", "indexKeywords": []any{"b"}}, clickhelpTestCredentials); err != nil {
		t.Fatalf("update topic: %v", err)
	}
	if body["updatedFields"] != "title,indexKeywords" {
		t.Fatalf("body = %#v", body)
	}

	if _, err = clickhelpExecute(executor, "clickhelp.search_portal", map[string]any{"query": "term", "projectIds": []any{"a", "b"}, "language": "en"}, clickhelpTestCredentials); err != nil {
		t.Fatalf("search portal: %v", err)
	}
	if query.Get("q") != "term" || query.Get("projectIds") != "a,b" || query.Get("lang") != "en" {
		t.Fatalf("query = %v", query)
	}
}

func TestClickhelpInvalidInput(t *testing.T) {
	t.Parallel()
	executor := &clickhelpExecutor{client: http.DefaultClient, baseURL: "https://portal.clickhelp.co/api/v2/"}

	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{name: "missing project", action: "clickhelp.get_project", input: map[string]any{}},
		{name: "missing topic", action: "clickhelp.get_topic", input: map[string]any{"projectId": "p1"}},
		{name: "missing create topic id", action: "clickhelp.create_topic", input: map[string]any{"projectId": "p1"}},
		{name: "no update fields", action: "clickhelp.update_topic", input: map[string]any{"projectId": "p1", "topicId": "t1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := clickhelpExecute(executor, tc.action, tc.input, clickhelpTestCredentials)
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestClickhelpUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := clickhelpTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})
	_, err := clickhelpExecute(executor, "clickhelp.list_projects", nil, clickhelpTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	missing := clickhelpTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"missing"}`))
	})
	_, err = clickhelpExecute(missing, "clickhelp.get_project", map[string]any{"projectId": "p1"}, clickhelpTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusNotFound)
}

func TestClickhelpCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := &clickhelpExecutor{client: http.DefaultClient, baseURL: "https://portal.clickhelp.co/api/v2/"}

	for _, credentials := range []string{
		"",
		`{"login":"login","portalUrl":"https://portal.clickhelp.co"}`,
		`{"apiKey":"key","portalUrl":"https://portal.clickhelp.co"}`,
		`{"apiKey":"key","login":"login"}`,
		`{"apiKey":"key","login":"login","portalUrl":"http://portal.clickhelp.co"}`,
		`{"apiKey":"key","login":"login","portalUrl":"https://user:pass@portal.clickhelp.co"}`,
		`not-json`,
	} {
		_, err := clickhelpExecute(executor, "clickhelp.list_projects", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestClickhelpRejectsPrivatePortal(t *testing.T) {
	t.Parallel()
	executor := &clickhelpExecutor{client: http.DefaultClient, baseURL: "https://portal.clickhelp.co/api/v2/"}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "clickhelp.list_projects",
		Credentials: `{"apiKey":"key","login":"login","portalUrl":"https://127.0.0.1"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestClickhelpRedirectClientRechecksTargets(t *testing.T) {
	t.Parallel()

	executor := NewClickhelpExecutor()
	private := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/internal", nil)
	if err := executor.redirectClient(context.Background()).CheckRedirect(private, nil); err == nil {
		t.Fatal("redirect to private address was allowed")
	}
	public := httptest.NewRequest(http.MethodGet, "http://93.184.216.34/api/v2/projects", nil)
	if err := executor.redirectClient(context.Background()).CheckRedirect(public, nil); err != nil {
		t.Fatalf("redirect to public address failed: %v", err)
	}
	if err := executor.redirectClient(allowPrivateTestContext(context.Background())).CheckRedirect(private, nil); err != nil {
		t.Fatalf("private network redirect should be allowed: %v", err)
	}
}
