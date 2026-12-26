package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const prerenderTestCredentials = `{"apiKey":"prerender-secret"}`

func newPrerenderTestExecutor(t *testing.T, handler http.HandlerFunc) *prerenderExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPrerenderExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPrerenderActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		check  func(*testing.T, map[string]any)
	}{
		{
			"prerender.recache_urls",
			map[string]any{"urls": []any{"https://example.com/a"}, "adaptiveType": "mobile"},
			"/recache",
			func(t *testing.T, body map[string]any) {
				if body["prerenderToken"] != "prerender-secret" || body["adaptiveType"] != "mobile" {
					t.Errorf("unexpected body: %v", body)
				}
				urls, ok := body["urls"].([]any)
				if !ok || len(urls) != 1 || urls[0] != "https://example.com/a" {
					t.Errorf("urls = %v", body["urls"])
				}
			},
		},
		{
			"prerender.add_sitemap",
			map[string]any{"url": "https://example.com/sitemap.xml"},
			"/sitemap",
			func(t *testing.T, body map[string]any) {
				if body["prerenderToken"] != "prerender-secret" || body["url"] != "https://example.com/sitemap.xml" {
					t.Errorf("unexpected body: %v", body)
				}
			},
		},
		{
			"prerender.clear_cache",
			map[string]any{"query": "https://example.com%"},
			"/cache-clear",
			func(t *testing.T, body map[string]any) {
				if body["prerenderToken"] != "prerender-secret" || body["query"] != "https://example.com%" {
					t.Errorf("unexpected body: %v", body)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newPrerenderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodPost || r.URL.Path != tc.path {
					t.Errorf("%s %s, want POST %s", r.Method, r.URL.Path, tc.path)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				tc.check(t, body)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: prerenderTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			wantKey, wantValue := "accepted", any(true)
			if tc.action == "prerender.clear_cache" {
				wantKey, wantValue = "status", any("queued")
			}
			if !ok || result[wantKey] != wantValue {
				t.Fatalf("output = %v, want %s=%v", out, wantKey, wantValue)
			}
			if !called {
				t.Fatal("upstream not called")
			}
		})
	}

	status := newPrerenderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/cache-clear-status/prerender-secret" {
			t.Errorf("%s %s, want GET /cache-clear-status/prerender-secret", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"cache clear in progress"}`))
	})
	out, err := status.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prerender.get_cache_clear_status", Credentials: prerenderTestCredentials,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if result, ok := out.(map[string]any); !ok || result["status"] != "in_progress" {
		t.Fatalf("output = %v, want in_progress", out)
	}
}

func TestPrerenderValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPrerenderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"prerender-secret rejected"}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"prerender.recache_urls", map[string]any{"urls": []any{}}},
		{"prerender.recache_urls", map[string]any{"urls": []any{"not-a-url"}}},
		{"prerender.recache_urls", map[string]any{"urls": []any{"https://example.com"}, "adaptiveType": "tablet"}},
		{"prerender.add_sitemap", map[string]any{"url": "relative/path"}},
		{"prerender.clear_cache", map[string]any{"query": "  "}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: prerenderTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prerender.add_sitemap", Input: map[string]any{"url": "https://example.com/sitemap.xml"},
		Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prerender.get_cache_clear_status", Credentials: prerenderTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "prerender-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prerender.unknown", Credentials: prerenderTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPrerenderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prerender.add_sitemap", Input: map[string]any{"url": "https://example.com/sitemap.xml"},
		Credentials: prerenderTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
