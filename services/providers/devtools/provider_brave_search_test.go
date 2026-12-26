package devtools

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const braveSearchTestCredentials = `{"apiKey":"test-key"}`

func newBraveSearchTestExecutor(t *testing.T, handler http.HandlerFunc) *braveSearchExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBraveSearchExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBraveSearchWebSearch(t *testing.T) {
	t.Parallel()

	var method, path, token, accept string
	var query url.Values
	executor := newBraveSearchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.Query()
		token, accept = r.Header.Get("X-Subscription-Token"), r.Header.Get("accept")
		_, _ = io.WriteString(w, `{
			"type": "search",
			"query": {"original": "golang"},
			"web": {"results": [{"title": "Go"}]},
			"news": null
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "brave_search.web_search",
		Input:       map[string]any{"q": "golang", "count": float64(5), "spellcheck": true, "goggles": []any{"https://g/one", "https://g/two"}},
		Credentials: braveSearchTestCredentials,
	})
	if err != nil {
		t.Fatalf("web_search: %v", err)
	}
	if method != http.MethodGet || path != "/res/v1/web/search" {
		t.Fatalf("request = %s %s", method, path)
	}
	if token != "test-key" || accept != "application/json" {
		t.Fatalf("headers = token %q, accept %q", token, accept)
	}
	if query.Get("q") != "golang" || query.Get("count") != "5" || query.Get("spellcheck") != "true" {
		t.Fatalf("query = %v", query)
	}
	if goggles := query["goggles"]; len(goggles) != 2 || goggles[0] != "https://g/one" {
		t.Fatalf("goggles = %v", goggles)
	}

	payload := out.(map[string]any)
	if payload["type"] != "search" {
		t.Fatalf("type = %v", payload["type"])
	}
	if payload["query"].(map[string]any)["original"] != "golang" {
		t.Fatalf("query = %#v", payload["query"])
	}
	if _, ok := payload["news"]; !ok || payload["news"] != nil {
		t.Fatalf("news = %#v", payload["news"])
	}
}

func TestBraveSearchCollectionActions(t *testing.T) {
	t.Parallel()

	for action, path := range map[string]string{
		"brave_search.news_search":  "/res/v1/news/search",
		"brave_search.video_search": "/res/v1/videos/search",
		"brave_search.image_search": "/res/v1/images/search",
	} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()

			executor := newBraveSearchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != path {
					t.Errorf("path = %s", r.URL.Path)
				}
				_, _ = io.WriteString(w, `{"type":"search","query":{"original":"go"},"results":[{"title":"Go"}],"extra":{"x":1}}`)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    action,
				Input:       map[string]any{"q": "go", "goggles": "https://g/one"},
				Credentials: braveSearchTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", action, err)
			}
			payload := out.(map[string]any)
			results := payload["results"].([]map[string]any)
			if len(results) != 1 || results[0]["title"] != "Go" {
				t.Fatalf("results = %#v", results)
			}
			if payload["extra"].(map[string]any)["x"] != float64(1) {
				t.Fatalf("extra = %#v", payload["extra"])
			}
		})
	}
}

func TestBraveSearchErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newBraveSearchTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	status, body = http.StatusTooManyRequests, `{"error":{"detail":"slow down","code":"RATE_LIMITED"}}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "brave_search.web_search", Input: map[string]any{"q": "go"}, Credentials: braveSearchTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":{"detail":"bad token","code":"SUBSCRIPTION_TOKEN_INVALID"}}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "brave_search.web_search", Input: map[string]any{"q": "go"}, Credentials: braveSearchTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusBadRequest, `{"error":{"detail":"bad query"}}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "brave_search.web_search", Input: map[string]any{"q": "go"}, Credentials: braveSearchTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not json`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "brave_search.web_search", Input: map[string]any{"q": "go"}, Credentials: braveSearchTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "brave_search.web_search", Credentials: braveSearchTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "brave_search.web_search", Input: map[string]any{"q": "go"}})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "brave_search.unknown", Credentials: braveSearchTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
