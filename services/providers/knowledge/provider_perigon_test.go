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

const perigonTestCredentials = `{"apiKey":"perigonsecret"}`

func newPerigonTestExecutor(t *testing.T, handler http.HandlerFunc) *perigonExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPerigonExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPerigonActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		method   string
		wantPath string
	}{
		{"search articles", "perigon.search_articles", map[string]any{"q": "AI"}, http.MethodGet, "/v1/articles/all"},
		{"search stories", "perigon.search_stories", map[string]any{"q": "AI"}, http.MethodGet, "/v1/stories/all"},
		{"search sources", "perigon.search_sources", map[string]any{"domain": "example.com"}, http.MethodGet, "/v1/sources/all"},
		{"search topics", "perigon.search_topics", map[string]any{"category": "tech"}, http.MethodGet, "/v1/topics/all"},
		{"search journalists", "perigon.search_journalists", map[string]any{"name": "Alice"}, http.MethodGet, "/v1/journalists/all"},
		{"get journalist", "perigon.get_journalist", map[string]any{"id": "j1"}, http.MethodGet, "/v1/journalists/j1"},
		{"search people", "perigon.search_people", map[string]any{"name": "Bob"}, http.MethodGet, "/v1/people/all"},
		{"search companies", "perigon.search_companies", map[string]any{"domain": "acme.com"}, http.MethodGet, "/v1/companies/all"},
		{"search wikipedia", "perigon.search_wikipedia", map[string]any{"title": "Go"}, http.MethodGet, "/v1/wikipedia/all"},
		{"summarize news", "perigon.summarize_news", map[string]any{"q": "AI", "model": "x"}, http.MethodPost, "/v1/summarize"},
		{"vector news", "perigon.vector_search_news", map[string]any{"prompt": "AI"}, http.MethodPost, "/v1/vector/news/all"},
		{"vector wikipedia", "perigon.vector_search_wikipedia", map[string]any{"prompt": "Go"}, http.MethodPost, "/v1/vector/wikipedia/all"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPerigonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if r.Header.Get("x-api-key") != "perigonsecret" {
					t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
				}
				_, _ = w.Write([]byte(`{"status":200,"numResults":1,"results":[{"id":"r1"}],"articles":[{"id":"a1"}],"stories":[{"id":"s1"}],"data":[{"id":"d1"}],"total":1,"summary":"done"}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: perigonTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
			if result == nil {
				t.Fatal("nil result")
			}
		})
	}
}

func TestPerigonValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPerigonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad perigonsecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perigon.search_articles", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perigon.get_journalist", Credentials: perigonTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perigon.vector_search_news", Credentials: perigonTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perigon.unknown", Credentials: perigonTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perigon.search_articles", Credentials: perigonTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "perigonsecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	var body map[string]any
	summarize := newPerigonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"summary":"ok"}`))
	})
	_, err = summarize.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "perigon.summarize_news", Credentials: perigonTestCredentials,
		Input: map[string]any{"q": "AI", "model": "  sonar  "},
	})
	if err != nil || body["model"] != "sonar" {
		t.Fatalf("summarize body = %v, err = %v", body, err)
	}

	limited := newPerigonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perigon.search_articles", Credentials: perigonTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
