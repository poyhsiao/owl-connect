package devtools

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

const hasdataTestCredentials = `{"apiKey":"test-key"}`

func newHasdataTestExecutor(t *testing.T, handler http.HandlerFunc) *hasdataExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHasdataExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHasdataScrapeWeb(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotBody map[string]any
	executor := newHasdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		if r.Method != http.MethodPost || r.URL.Path != "/scrape/web" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"content":"hello"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hasdata.scrape_web",
		Input: map[string]any{
			"url":          "https://example.com",
			"outputFormat": []any{"markdown"},
			"extractRules": map[string]any{"title": "h1", "count": float64(2)},
			"headers":      map[string]any{"X-Test": "yes"},
			"screenshot":   true,
			"wait":         float64(500),
			"blockUrls":    []any{"ads.example.com"},
			"jsScenario":   []any{map[string]any{"action": "click"}},
		},
		Credentials: hasdataTestCredentials,
	})
	if err != nil {
		t.Fatalf("scrape_web: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("x-api-key = %q", gotKey)
	}
	if formats := gotBody["outputFormat"].([]any); len(formats) != 2 || formats[0] != "json" || formats[1] != "markdown" {
		t.Fatalf("outputFormat = %#v", gotBody["outputFormat"])
	}
	rules := gotBody["extractRules"].(map[string]any)
	if rules["title"] != "h1" || rules["count"] != "2" {
		t.Fatalf("extractRules = %#v", rules)
	}
	if gotBody["wait"] != float64(500) || gotBody["screenshot"] != true {
		t.Fatalf("body = %#v", gotBody)
	}
	if payload := out.(map[string]any)["payload"].(map[string]any); payload["content"] != "hello" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestHasdataScrapeDefaults(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newHasdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hasdata.scrape_web", Input: map[string]any{"url": "https://example.com"}, Credentials: hasdataTestCredentials,
	})
	if err != nil {
		t.Fatalf("scrape_web: %v", err)
	}
	formats := gotBody["outputFormat"].([]any)
	if len(formats) != 1 || formats[0] != "json" {
		t.Fatalf("outputFormat = %#v", formats)
	}
}

func TestHasdataSearchGoogleSerp(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newHasdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		if r.URL.Path != "/scrape/google/serp" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"organic":[]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hasdata.search_google_serp",
		Input: map[string]any{
			"q": "golang", "gl": "tw", "num": float64(10), "start": float64(20), "tbm": "lcl", "safe": "active",
		},
		Credentials: hasdataTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_google_serp: %v", err)
	}
	for name, want := range map[string]string{"q": "golang", "gl": "tw", "num": "10", "start": "20", "tbm": "lcl", "safe": "active"} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
}

func TestHasdataInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHasdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing url", map[string]any{}},
		{"output format not array", map[string]any{"url": "https://example.com", "outputFormat": "json"}},
		{"output format not strings", map[string]any{"url": "https://example.com", "outputFormat": []any{1}}},
		{"extract rules not object", map[string]any{"url": "https://example.com", "extractRules": []any{}}},
		{"ai rules not object", map[string]any{"url": "https://example.com", "aiExtractRules": "x"}},
		{"js scenario not array", map[string]any{"url": "https://example.com", "jsScenario": "x"}},
		{"block urls not array", map[string]any{"url": "https://example.com", "blockUrls": "x"}},
		{"missing q", map[string]any{}},
		{"lcl start not multiple", map[string]any{"q": "x", "tbm": "lcl", "start": float64(7)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			action := "hasdata.scrape_web"
			if _, ok := test.input["q"]; ok || test.name == "missing q" {
				action = "hasdata.search_google_serp"
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Input: test.input, Credentials: hasdataTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHasdataMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, body := range []string{``, `nope`, `[]`} {
		executor := newHasdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hasdata.scrape_web", Input: map[string]any{"url": "https://example.com"}, Credentials: hasdataTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	}
}

func TestHasdataUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"error":"bad url"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newHasdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "hasdata.scrape_web", Input: map[string]any{"url": "https://example.com"}, Credentials: hasdataTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestHasdataCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newHasdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hasdata.scrape_web", Input: map[string]any{"url": "https://example.com"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestHasdataUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewHasdataExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hasdata.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
