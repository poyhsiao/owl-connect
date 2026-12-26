package social

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func foremTestExecutor(t *testing.T, handler http.HandlerFunc) *foremExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &foremExecutor{client: server.Client(), baseURL: server.URL}
}

func foremExecute(e *foremExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"forem-secret"}`,
	})
}

func TestForemExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, query, key, accept string
	var body map[string]any
	e := foremTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, key, accept = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("api-key"), r.Header.Get("accept")
		if method == http.MethodPost || method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		_, _ = w.Write([]byte(`{"id":1,"title":"Hello","slug":"hello"}`))
	})

	out, err := foremExecute(e, "forem.get_current_user", nil)
	if err != nil || path != "/api/users/me" || key != "forem-secret" || accept != "application/vnd.forem.api-v1+json" || out.(map[string]any)["user"] == nil {
		t.Fatalf("get_current_user: %v %s %s %s %#v", err, path, key, accept, out)
	}

	_, err = foremExecute(e, "forem.list_articles", map[string]any{"tag": "go", "tags": []any{"api", "web"}, "state": "all"})
	if err != nil || path != "/api/articles" || query != "state=all&tag=go&tags=api%2Cweb" {
		t.Fatalf("list_articles: %v %s %s", err, path, query)
	}

	_, err = foremExecute(e, "forem.list_my_articles", map[string]any{"scope": "published", "page": 2})
	if err != nil || path != "/api/articles/me/published" || query != "page=2" {
		t.Fatalf("list_my_articles: %v %s %s", err, path, query)
	}

	_, err = foremExecute(e, "forem.get_article", map[string]any{"articleId": 12})
	if err != nil || path != "/api/articles/12" {
		t.Fatalf("get_article: %v %s", err, path)
	}

	_, err = foremExecute(e, "forem.get_article_by_path", map[string]any{"username": "kim", "slug": "a/b"})
	if err != nil || path != "/api/articles/kim/a%2Fb" {
		t.Fatalf("get_article_by_path: %v %s", err, path)
	}

	out, err = foremExecute(e, "forem.create_article", map[string]any{"title": "Hello", "bodyMarkdown": "# Hi", "tags": []any{"go", "api"}})
	if err != nil || method != http.MethodPost || body["article"].(map[string]any)["body_markdown"] != "# Hi" || body["article"].(map[string]any)["tags"] != "go, api" {
		t.Fatalf("create_article: %v %s %#v", err, method, body)
	}
	if out.(map[string]any)["article"] == nil {
		t.Fatalf("article = %#v", out)
	}

	_, err = foremExecute(e, "forem.update_article", map[string]any{"articleId": 12, "title": "New"})
	if err != nil || method != http.MethodPut || path != "/api/articles/12" || body["article"].(map[string]any)["title"] != "New" {
		t.Fatalf("update_article: %v %s %s %#v", err, method, path, body)
	}

	_, err = foremExecute(e, "forem.list_comments", map[string]any{"articleId": 12})
	if err != nil || path != "/api/comments" || query != "a_id=12" {
		t.Fatalf("list_comments: %v %s %s", err, path, query)
	}

	_, err = foremExecute(e, "forem.get_comment", map[string]any{"commentId": 3})
	if err != nil || path != "/api/comments/3" {
		t.Fatalf("get_comment: %v %s", err, path)
	}

	_, err = foremExecute(e, "forem.list_tags", map[string]any{"perPage": 10})
	if err != nil || path != "/api/tags" || query != "per_page=10" {
		t.Fatalf("list_tags: %v %s %s", err, path, query)
	}
}

func TestForemExecutorValidation(t *testing.T) {
	t.Parallel()
	e := foremTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := foremExecute(e, "forem.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"forem.get_article", map[string]any{"articleId": 0}},
		{"forem.get_article_by_path", map[string]any{"username": "u"}},
		{"forem.create_article", map[string]any{"title": "t"}},
		{"forem.update_article", map[string]any{"articleId": 1}},
		{"forem.list_comments", map[string]any{}},
		{"forem.list_comments", map[string]any{"articleId": 1, "podcastEpisodeId": 2}},
		{"forem.list_articles", map[string]any{"state": "invalid"}},
		{"forem.list_my_articles", map[string]any{"scope": "invalid"}},
	} {
		_, err = foremExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "forem.get_current_user", Credentials: `{"apiKey":"k","baseUrl":"http://dev.to"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestForemExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := foremTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid forem-secret"}`))
	})
	_, err := foremExecute(e, "forem.get_current_user", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "forem-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := foremTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = foremExecute(e429, "forem.get_current_user", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)
}

func TestForemExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := foremTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "forem.get_current_user", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
