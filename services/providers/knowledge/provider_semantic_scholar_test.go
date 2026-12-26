package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const semanticScholarTestCredentials = `{"apiKey":"semantic-secret"}`

func newSemanticScholarTestExecutor(t *testing.T, handler http.HandlerFunc) *semanticScholarExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSemanticScholarExecutor()
	executor.client, executor.graphBaseURL, executor.recommendationsURL = server.Client(), server.URL+"/graph/v1", server.URL+"/recommendations/v1"
	return executor
}

func TestSemanticScholarActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"semantic_scholar.get_paper", http.MethodGet, "/graph/v1/paper/P1?fields=title", map[string]any{"paperId": "P1", "fields": "title"}, `{"paperId":"P1"}`},
		{"semantic_scholar.get_papers", http.MethodPost, "/graph/v1/paper/batch", map[string]any{"paperIds": []any{"P1", "P2"}}, `[{"paperId":"P1"}]`},
		{"semantic_scholar.search_papers", http.MethodGet, "/graph/v1/paper/search?query=ai", map[string]any{"query": "ai"}, `{"total":1,"data":[{"paperId":"P1"}]}`},
		{"semantic_scholar.bulk_search_papers", http.MethodGet, "/graph/v1/paper/search/bulk?token=t1", map[string]any{"token": "t1"}, `{"token":"t2","data":[{"paperId":"P1"}]}`},
		{"semantic_scholar.match_paper_title", http.MethodGet, "/graph/v1/paper/search/match?query=title", map[string]any{"query": "title"}, `{"paperId":"P1"}`},
		{"semantic_scholar.autocomplete_papers", http.MethodGet, "/graph/v1/paper/autocomplete?query=ti", map[string]any{"query": "ti"}, `{"matches":[{"title":"title"}]}`},
		{"semantic_scholar.get_paper_authors", http.MethodGet, "/graph/v1/paper/P1/authors", map[string]any{"paperId": "P1"}, `{"data":[{"authorId":"A1"}]}`},
		{"semantic_scholar.get_paper_citations", http.MethodGet, "/graph/v1/paper/P1/citations", map[string]any{"paperId": "P1"}, `{"data":[{"citingPaper":{"paperId":"P2"}}]}`},
		{"semantic_scholar.get_paper_references", http.MethodGet, "/graph/v1/paper/P1/references", map[string]any{"paperId": "P1"}, `{"data":[]}`},
		{"semantic_scholar.search_authors", http.MethodGet, "/graph/v1/author/search?query=Ada", map[string]any{"query": "Ada"}, `{"data":[{"authorId":"A1"}]}`},
		{"semantic_scholar.get_author", http.MethodGet, "/graph/v1/author/A1", map[string]any{"authorId": "A1"}, `{"authorId":"A1"}`},
		{"semantic_scholar.get_authors", http.MethodPost, "/graph/v1/author/batch", map[string]any{"authorIds": []any{"A1"}}, `[{"authorId":"A1"}]`},
		{"semantic_scholar.get_author_papers", http.MethodGet, "/graph/v1/author/A1/papers", map[string]any{"authorId": "A1"}, `{"data":[{"paperId":"P1"}]}`},
		{"semantic_scholar.search_snippets", http.MethodGet, "/graph/v1/snippet/search?query=ai", map[string]any{"query": "ai"}, `{"total":1,"data":[{"snippet":"s"}]}`},
		{"semantic_scholar.recommend_for_paper", http.MethodGet, "/recommendations/v1/papers/forpaper/P1", map[string]any{"paperId": "P1"}, `{"recommendedPapers":[{"paperId":"P2"}]}`},
		{"semantic_scholar.recommend_papers", http.MethodPost, "/recommendations/v1/papers/", map[string]any{"positivePaperIds": []any{"P1"}}, `{"recommendedPapers":[{"paperId":"P2"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSemanticScholarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if got := r.Header.Get("x-api-key"); got != "semantic-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if tc.method == http.MethodPost {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if len(body) == 0 {
						t.Error("empty POST body")
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: semanticScholarTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSemanticScholarValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSemanticScholarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"semantic-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semantic_scholar.get_paper", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semantic_scholar.get_paper", Credentials: semanticScholarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semantic_scholar.get_papers", Credentials: semanticScholarTestCredentials, Input: map[string]any{"paperIds": "not-array"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semantic_scholar.get_paper", Credentials: semanticScholarTestCredentials, Input: map[string]any{"paperId": "P1"}})
	if err == nil || strings.Contains(err.Error(), "semantic-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semantic_scholar.unknown", Credentials: semanticScholarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSemanticScholarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semantic_scholar.get_paper", Credentials: semanticScholarTestCredentials, Input: map[string]any{"paperId": "P1"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
