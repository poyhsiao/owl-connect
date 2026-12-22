package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func mediastackTestExecutor(t *testing.T, handler http.HandlerFunc) *mediastackExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMediastackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v1"

	return executor
}

func mediastackExecute(executor *mediastackExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

const mediastackPaginationPayload = `"pagination":{"limit":25,"offset":0,"count":1,"total":10}`

func TestMediastackExecutorSearchSources(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := mediastackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sources" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[{"id":"abc","name":"Example","description":" ","category":"general","country":"us","language":"en","url":"https://example.com"}],`+mediastackPaginationPayload+`}`)
	})

	out, err := mediastackExecute(executor, "mediastack.search_news_sources", map[string]any{"search": "News", "countries": "us", "limit": 25, "offset": 0}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("access_key") != "secret" || lastQuery.Get("search") != "News" || lastQuery.Get("countries") != "us" || lastQuery.Get("limit") != "25" || lastQuery.Get("offset") != "0" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	sources, _ := result["sources"].([]any)
	if len(sources) != 1 {
		t.Fatalf("sources = %#v", result["sources"])
	}
	source, _ := sources[0].(map[string]any)
	if source["name"] != "Example" || source["description"] != nil {
		t.Fatalf("source = %#v", source)
	}
	pagination, _ := result["pagination"].(map[string]any)
	if pagination["total"] != 10 {
		t.Fatalf("pagination = %#v", pagination)
	}
}

func TestMediastackExecutorSearchNews(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := mediastackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/news" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[{"author":"A","title":"T","description":null,"url":"https://x","source":"S","image":null,"category":"c","language":"en","country":"us","published_at":"2024-01-01"}],`+mediastackPaginationPayload+`}`)
	})

	out, err := mediastackExecute(executor, "mediastack.search_live_news", map[string]any{"keywords": "go", "sort": "popularity", "limit": 10}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("keywords") != "go" || lastQuery.Get("sort") != "popularity" || lastQuery.Get("limit") != "10" || lastQuery.Has("offset") {
		t.Fatalf("query = %v", lastQuery)
	}
	result, _ := out.(map[string]any)
	articles, _ := result["articles"].([]any)
	article, _ := articles[0].(map[string]any)
	if article["title"] != "T" || article["image"] != nil || article["publishedAt"] != "2024-01-01" {
		t.Fatalf("article = %#v", article)
	}
}

func TestMediastackExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := mediastackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"search": ""}, {"search": 42}, {"search": "x", "limit": 1.5}} {
		_, err := mediastackExecute(executor, "mediastack.search_news_sources", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := mediastackExecute(executor, "mediastack.search_live_news", map[string]any{"limit": "10"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mediastack.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestMediastackExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"error":{"message":"bad filter"}}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{"error":{"message":"boom"}}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := mediastackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := mediastackExecute(executor, "mediastack.search_live_news", map[string]any{}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestMediastackExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	bodies := map[string]string{
		"empty":              ``,
		"non-json":           `not json`,
		"array":              `[]`,
		"missing data":       `{` + mediastackPaginationPayload + `}`,
		"missing pagination": `{"data":[]}`,
		"bad pagination":     `{"data":[],"pagination":{"limit":1}}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := mediastackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			_, err := mediastackExecute(executor, "mediastack.search_live_news", map[string]any{}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestMediastackExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := mediastackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := mediastackExecute(executor, "mediastack.search_live_news", map[string]any{}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
