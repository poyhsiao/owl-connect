package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const hyperbrowserCredentials = `{"apiKey":"hb-secret-key"}`

func newHyperbrowserTestExecutor(t *testing.T, handler http.HandlerFunc) *hyperbrowserExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHyperbrowserExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHyperbrowserActions(t *testing.T) {
	t.Parallel()

	var gotKey, gotMethod, gotPath, gotQuery string
	var gotBody map[string]any
	executor := newHyperbrowserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotMethod = r.Header.Get("x-api-key"), r.Method
		gotPath, gotQuery = r.URL.EscapedPath(), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	for _, test := range []struct {
		action string
		method string
		path   string
		input  map[string]any
		query  string
		body   string
	}{
		{"hyperbrowser.fetch_page", http.MethodPost, "/api/web/fetch", map[string]any{"url": "https://example.com", "outputs": map[string]any{"formats": []any{"markdown"}}}, "", "url"},
		{"hyperbrowser.search_web", http.MethodPost, "/api/web/search", map[string]any{"query": "cats"}, "", "query"},
		{"hyperbrowser.start_web_crawl", http.MethodPost, "/api/web/crawl", map[string]any{"url": "https://example.com", "stealth": "ultra"}, "", "stealth"},
		{"hyperbrowser.get_web_crawl_status", http.MethodGet, "/api/web/crawl/c1/status", map[string]any{"id": "c1"}, "", ""},
		{"hyperbrowser.get_web_crawl_results", http.MethodGet, "/api/web/crawl/c1", map[string]any{"id": "c1", "page": float64(2), "batchSize": float64(10)}, "batchSize=10&page=2", ""},
	} {
		t.Run(test.action, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: hyperbrowserCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if gotKey != "hb-secret-key" || gotMethod != test.method || gotPath != test.path || gotQuery != test.query {
				t.Fatalf("%s request = %s %s?%s key=%q", test.action, gotMethod, gotPath, gotQuery, gotKey)
			}
			if test.body != "" && gotBody[test.body] == nil {
				t.Fatalf("%s body = %#v", test.action, gotBody)
			}
		})
	}
}

func TestHyperbrowserInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHyperbrowserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing fetch url", "hyperbrowser.fetch_page", map[string]any{}},
		{"missing crawl url", "hyperbrowser.start_web_crawl", map[string]any{}},
		{"bad stealth", "hyperbrowser.start_web_crawl", map[string]any{"url": "https://example.com", "stealth": "super"}},
		{"missing search query", "hyperbrowser.search_web", map[string]any{}},
		{"missing status id", "hyperbrowser.get_web_crawl_status", map[string]any{}},
		{"missing results id", "hyperbrowser.get_web_crawl_results", map[string]any{}},
		{"negative page", "hyperbrowser.get_web_crawl_results", map[string]any{"id": "c1", "page": float64(-1)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: hyperbrowserCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHyperbrowserCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newHyperbrowserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hyperbrowser.fetch_page", Input: map[string]any{"url": "https://example.com"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow hb-secret-key"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad hb-secret-key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"details":{"message":"bad url"}}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newHyperbrowserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "hyperbrowser.fetch_page", Input: map[string]any{"url": "https://example.com"}, Credentials: hyperbrowserCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "hb-secret-key") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestHyperbrowserUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewHyperbrowserExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "hyperbrowser.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
