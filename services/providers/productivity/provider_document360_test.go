package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const document360Credentials = `{"apiKey":"d360-secret"}`

func newDocument360TestExecutor(t *testing.T, handler http.HandlerFunc) *Document360Executor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &Document360Executor{Client: server.Client(), BaseURL: server.URL}
}

func TestDocument360Actions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name: "list workspaces", action: "document360.list_workspaces",
			method: http.MethodGet, path: "/v2/ProjectVersions",
			payload: `{"success":true,"data":[{"id":"w1","version_code_name":"Main","is_main_version":true,"version_number":1,"language_versions":[{"id":"l1","code":"en","name":"English"}]}]}`,
			check: func(t *testing.T, out map[string]any) {
				workspaces := out["workspaces"].([]any)
				if len(workspaces) != 1 || workspaces[0].(map[string]any)["versionCodeName"] != "Main" {
					t.Fatalf("workspaces = %#v", workspaces)
				}
				if out["meta"].(map[string]any)["success"] != true {
					t.Fatalf("meta = %#v", out["meta"])
				}
			},
		},
		{
			name: "list workspace articles", action: "document360.list_workspace_articles",
			input:  map[string]any{"projectVersionId": "w/1", "langCode": "en", "page": 2, "hitsPerPage": 10, "securityVisibility": 1},
			method: http.MethodGet, path: "/v2/ProjectVersions/w%2F1/articles",
			query:   "hitsPerPage=10&langCode=en&page=2&securityVisibility=1",
			payload: `{"success":true,"data":[{"id":"a1","title":"Getting started","language_code":"en"}],"pagination":{"total":1}}`,
			check: func(t *testing.T, out map[string]any) {
				articles := out["articles"].([]any)
				if len(articles) != 1 || articles[0].(map[string]any)["title"] != "Getting started" {
					t.Fatalf("articles = %#v", articles)
				}
				if out["pagination"].(map[string]any)["total"] != float64(1) {
					t.Fatalf("pagination = %#v", out["pagination"])
				}
			},
		},
		{
			name: "get workspace categories", action: "document360.get_workspace_categories",
			input:  map[string]any{"projectVersionId": "w1", "excludeArticles": true, "langCode": "en", "includeCategoryDescription": true, "securityVisibility": 1},
			method: http.MethodGet, path: "/v2/ProjectVersions/w1/categories",
			query:   "excludeArticles=true&includeCategoryDescription=true&langCode=en&securityVisibility=1",
			payload: `{"success":true,"data":[{"id":"c1","name":"Guides","child_categories":[{"id":"c2","name":"Basics"}]}]}`,
			check: func(t *testing.T, out map[string]any) {
				categories := out["categories"].([]any)
				if len(categories) != 1 || len(categories[0].(map[string]any)["childCategories"].([]any)) != 1 {
					t.Fatalf("categories = %#v", categories)
				}
			},
		},
		{
			name: "search workspace", action: "document360.search_workspace",
			input:  map[string]any{"projectVersionId": "w1", "langCode": "en", "searchQuery": "install", "page": 1, "hitsPerPage": 5},
			method: http.MethodGet, path: "/v2/ProjectVersions/w1/en",
			query:   "hitsPerPage=5&page=1&searchQuery=install",
			payload: `{"success":true,"data":{"hits":[{"article_id":"a1","title":"Install","_snippet_result":{"content":{"value":"<em>Install</em>","match_level":"full"}}}],"nb_hits":1,"page":1,"nb_pages":1,"hits_per_page":5,"processing_time_ms":3,"query":"install"}}`,
			check: func(t *testing.T, out map[string]any) {
				hits := out["hits"].([]any)
				if len(hits) != 1 || hits[0].(map[string]any)["snippet"].(map[string]any)["matchLevel"] != "full" {
					t.Fatalf("hits = %#v", hits)
				}
				if out["totalHits"] != 1 || out["processingTimeMs"] != 3 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDocument360TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("api_token") != "d360-secret" {
					t.Errorf("api_token = %q", r.Header.Get("api_token"))
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: document360Credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDocument360ValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDocument360TestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow d360-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"document360.list_workspace_articles", nil},
		{"document360.get_workspace_categories", map[string]any{"projectVersionId": ""}},
		{"document360.search_workspace", map[string]any{"projectVersionId": "w1"}},
		{"document360.search_workspace", map[string]any{"projectVersionId": "w1", "langCode": "en"}},
		{"document360.list_workspace_articles", map[string]any{"projectVersionId": "w1", "page": "1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: document360Credentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "document360.list_workspaces", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "document360.list_workspaces", Credentials: document360Credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "d360-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":[{"description":"bad d360-secret"}]}`))
	})
	errorExecutor := &Document360Executor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "document360.list_workspaces", Credentials: document360Credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "d360-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "document360.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
