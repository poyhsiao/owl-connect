package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mrscraperTestCredentials = `{"apiKey":"scraper-secret"}`

func newMrScraperTestExecutor(t *testing.T, handler http.HandlerFunc) *mrScraperExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMrScraperExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/"

	return executor
}

func TestMrScraperActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotQuery url.Values
	var gotBody map[string]any
	var gotToken string
	executor := newMrScraperTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery, gotToken = r.Method, r.URL.Path, r.URL.Query(), r.Header.Get("x-api-token")
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		if r.URL.Query().Get("html") == "true" {
			_, _ = io.WriteString(w, `<html>hi</html>`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"title":"Example"},"runtime":1.2}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mrscraper.fetch_html",
		Input:       map[string]any{"url": "https://example.com", "waitUntil": "load"},
		Credentials: mrscraperTestCredentials,
	})
	if err != nil {
		t.Fatalf("fetch_html: %v", err)
	}
	if out.(map[string]any)["html"] != "<html>hi</html>" || gotMethod != http.MethodGet || gotQuery.Get("token") != "scraper-secret" {
		t.Errorf("out=%#v method=%s query=%v", out, gotMethod, gotQuery)
	}

	cases := []struct {
		action, agent string
		extra         map[string]any
	}{
		{"mrscraper.scrape_markdown", "", map[string]any{"markdown": true}},
		{"mrscraper.scrape_json", "general", map[string]any{"prompt": "extract title"}},
		{"mrscraper.scrape_listing", "listing", map[string]any{"maxPages": float64(2), "super": true}},
		{"mrscraper.scrape_sitemap", "map", map[string]any{"maxDepth": float64(3)}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			input := map[string]any{"url": "https://example.com"}
			for k, v := range tc.extra {
				input[k] = v
			}
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: input, Credentials: mrscraperTestCredentials,
			}); err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != http.MethodPost || gotPath != "/" || gotToken != "scraper-secret" || gotBody["agent"] != tc.agent {
				t.Errorf("got %s %s token=%q body=%#v", gotMethod, gotPath, gotToken, gotBody)
			}
		})
	}
}

func TestMrScraperErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMrScraperTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":true,"message":"invalid scraper-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mrscraper.scrape_json", Input: map[string]any{}, Credentials: mrscraperTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mrscraper.scrape_json", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mrscraper.unknown", Credentials: mrscraperTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mrscraper.scrape_json", Input: map[string]any{"url": "https://example.com"}, Credentials: mrscraperTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "scraper-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
