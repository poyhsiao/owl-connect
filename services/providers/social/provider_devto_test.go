package social

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const devtoTestCredentials = `{"apiKey":"devto-secret"}`

func newDevtoTestExecutor(t *testing.T, handler http.HandlerFunc) *devtoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &devtoExecutor{client: server.Client(), baseURL: server.URL + "/api"}
}

func TestDevtoActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		action    string
		input     map[string]any
		method    string
		path      string
		wantQuery string
		wantBody  string
		response  string
	}{
		{"list_articles", "devto.list_articles", map[string]any{"tag": "go", "perPage": 5}, http.MethodGet, "/api/articles", "per_page=5&tag=go", "", `[{"id":1}]`},
		{"list_latest_articles", "devto.list_latest_articles", map[string]any{"page": 2}, http.MethodGet, "/api/articles/latest", "page=2", "", `[{"id":2}]`},
		{"get_article", "devto.get_article", map[string]any{"articleId": 123}, http.MethodGet, "/api/articles/123", "", "", `{"id":123}`},
		{"get_article_by_path", "devto.get_article_by_path", map[string]any{"username": "alice", "slug": "hello"}, http.MethodGet, "/api/articles/alice/hello", "", "", `{"id":4}`},
		{"list_organization_articles", "devto.list_organization_articles", map[string]any{"organizationUsername": "org"}, http.MethodGet, "/api/organizations/org/articles", "", "", `[]`},
		{"get_organization", "devto.get_organization", map[string]any{"organizationUsername": "org"}, http.MethodGet, "/api/organizations/org", "", "", `{"name":"org"}`},
		{"list_videos", "devto.list_videos", map[string]any{}, http.MethodGet, "/api/videos", "", "", `[]`},
		{"list_tags", "devto.list_tags", map[string]any{}, http.MethodGet, "/api/tags", "", "", `[]`},
		{"get_current_user", "devto.get_current_user", map[string]any{}, http.MethodGet, "/api/users/me", "", "", `{"id":1,"username":"alice"}`},
		{"list_my_articles", "devto.list_my_articles", map[string]any{"status": "draft"}, http.MethodGet, "/api/articles/me", "", "", `[]`},
		{"create_article", "devto.create_article", map[string]any{"title": "Hi", "bodyMarkdown": "# Hi", "tags": []any{"go", "api"}}, http.MethodPost, "/api/articles", "", `"tags":"go,api"`, `{"id":9}`},
		{"update_article", "devto.update_article", map[string]any{"articleId": "9", "title": "Hi", "bodyMarkdown": "# Hi"}, http.MethodPut, "/api/articles/9", "", `"title":"Hi"`, `{"id":9}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDevtoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				if got := r.URL.RawQuery; got != test.wantQuery {
					t.Errorf("query = %q, want %q", got, test.wantQuery)
				}
				if got := r.Header.Get("api-key"); got != "devto-secret" {
					t.Errorf("api-key = %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: devtoTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if out == nil {
				t.Errorf("%s returned nil", test.action)
			}
		})
	}
}

func TestDevtoValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDevtoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = io.WriteString(w, `{"error":"bad devto-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "devto.create_article",
		Credentials: devtoTestCredentials,
		Input:       map[string]any{"title": "Hi", "bodyMarkdown": "# Hi"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusUnprocessableEntity)
	if strings.Contains(err.Error(), "devto-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "devto.create_article", Credentials: devtoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "devto.get_current_user", Credentials: `not json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
