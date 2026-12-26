package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const storyblokTestCredentials = `{"apiKey":"story-secret","values":{"region":"eu"}}`

func newStoryblokTestExecutor(t *testing.T, handler http.HandlerFunc) *storyblokExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStoryblokExecutor()
	executor.client = server.Client()
	executor.baseURLByRegion = map[string]string{"eu": server.URL, "us": server.URL}
	return executor
}

func TestStoryblokActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantPath   string
		wantQuery  string
		pagination bool
	}{
		{action: "storyblok.get_space", wantPath: "/spaces/me", wantQuery: "token=story-secret"},
		{action: "storyblok.list_stories", input: map[string]any{"page": 2, "per_page": 10}, wantPath: "/stories", wantQuery: "page=2&per_page=10&token=story-secret", pagination: true},
		{action: "storyblok.get_story", input: map[string]any{"story": "articles/hello world"}, wantPath: "/stories/articles/hello%20world", wantQuery: "token=story-secret"},
		{action: "storyblok.list_links", wantPath: "/links", wantQuery: "token=story-secret", pagination: true},
		{action: "storyblok.list_datasources", wantPath: "/datasources", wantQuery: "token=story-secret", pagination: true},
		{action: "storyblok.list_datasource_entries", input: map[string]any{"datasource": "categories"}, wantPath: "/datasource_entries/", wantQuery: "datasource=categories&token=story-secret", pagination: true},
		{action: "storyblok.list_tags", wantPath: "/tags", wantQuery: "token=story-secret"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStoryblokTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.EscapedPath(), tc.wantPath)
				}
				if r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if tc.pagination {
					w.Header().Set("total", "42")
					w.Header().Set("per_page", "10")
				}
				_, _ = w.Write([]byte(`{"stories":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: storyblokTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.pagination {
				pagination, ok := record["pagination"].(map[string]any)
				if !ok || pagination["total"] != 42 {
					t.Fatalf("pagination = %v", record["pagination"])
				}
			}
		})
	}
}

func TestStoryblokValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newStoryblokTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"story-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storyblok.get_space", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storyblok.get_space", Credentials: `{"apiKey":"story-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storyblok.get_story", Credentials: storyblokTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storyblok.get_space", Credentials: storyblokTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "story-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storyblok.unknown", Credentials: storyblokTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newStoryblokTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storyblok.get_space", Credentials: storyblokTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
