package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newBeamerTestExecutor(t *testing.T, handler http.HandlerFunc) *beamerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBeamerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

const beamerTestCredentials = `{"apiKey":"secret"}`

func TestBeamerActions(t *testing.T) {
	t.Parallel()

	var apiKey string
	var query url.Values
	var body map[string]any
	executor := newBeamerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("Beamer-Api-Key")
		query = r.URL.Query()
		switch r.URL.Path {
		case "/url":
			_, _ = io.WriteString(w, `{"url":"https://feed.example.com"}`)
		case "/unread/count":
			_, _ = io.WriteString(w, `{"count":3}`)
		case "/posts":
			if r.Method == http.MethodPost {
				_ = json.NewDecoder(r.Body).Decode(&body)
				_, _ = io.WriteString(w, `{"id":9,"published":true,"views":4,"translations":[{"title":"t"}]}`)
				return
			}
			_, _ = io.WriteString(w, `[{"id":1,"date":"2026-01-01","published":"true","views":"7"}]`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "beamer.get_feed_url", Credentials: beamerTestCredentials,
		Input: map[string]any{"language": "en", "filterByUrl": true, "filter": "plan"},
	})
	if err != nil {
		t.Fatalf("get_feed_url: %v", err)
	}
	if apiKey != "secret" || out.(map[string]any)["feedUrl"] != "https://feed.example.com" {
		t.Fatalf("apiKey = %q, out = %#v", apiKey, out)
	}
	if query.Get("language") != "EN" || query.Get("filterByUrl") != "true" || query.Get("filter") != "plan" {
		t.Fatalf("query = %#v", query)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "beamer.count_unread_posts", Credentials: beamerTestCredentials,
		Input: map[string]any{"filterByUserId": true, "userId": "u1"},
	})
	if err != nil || out.(map[string]any)["count"] != 3 {
		t.Fatalf("count_unread_posts: %#v %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "beamer.list_posts", Credentials: beamerTestCredentials,
		Input: map[string]any{"page": float64(2), "maxResults": float64(5), "published": false},
	})
	if err != nil {
		t.Fatalf("list_posts: %v", err)
	}
	posts := out.(map[string]any)["posts"].([]any)
	first := posts[0].(map[string]any)
	if first["published"] != true || first["views"] != 7 {
		t.Fatalf("post = %#v", first)
	}
	if query.Get("page") != "2" || query.Get("maxResults") != "5" || query.Get("published") != "false" {
		t.Fatalf("list query = %#v", query)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "beamer.create_post", Credentials: beamerTestCredentials,
		Input: map[string]any{"title": []any{"Hello"}, "content": []any{"World"}, "linkText": []any{"Read"}, "language": []any{"en"}},
	})
	if err != nil {
		t.Fatalf("create_post: %v", err)
	}
	if body["category"] != nil {
		t.Fatalf("body = %#v", body)
	}
	if titles := body["title"].([]any); len(titles) != 1 || titles[0] != "Hello" {
		t.Fatalf("body title = %#v", body["title"])
	}
	if languages := body["language"].([]any); len(languages) != 1 || languages[0] != "EN" {
		t.Fatalf("body language = %#v", body["language"])
	}
	if out.(map[string]any)["post"].(map[string]any)["id"] != "9" {
		t.Fatalf("created = %#v", out)
	}
}

func TestBeamerInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBeamerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"beamer.count_unread_posts", map[string]any{"filterByUserId": true}},
		{"beamer.list_posts", map[string]any{"filterByUserId": true}},
		{"beamer.list_posts", map[string]any{"page": float64(0)}},
		{"beamer.create_post", map[string]any{"content": []any{"x"}}},
		{"beamer.create_post", map[string]any{"title": []any{"x"}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: beamerTestCredentials, Input: test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestBeamerUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"bad"}`, "provider_error", http.StatusBadRequest},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
		{"missing feed url", http.StatusOK, `{}`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBeamerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "beamer.get_feed_url", Credentials: beamerTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBeamerCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBeamerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "beamer.get_feed_url", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBeamerUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBeamerExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "beamer.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestBeamerProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := NewBeamerProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/posts", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
