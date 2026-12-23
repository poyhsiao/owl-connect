package ai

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

const altTextAITestCredentials = `{"apiKey":"alt-secret"}`

func newAltTextAITestExecutor(t *testing.T, handler http.HandlerFunc) *altTextAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &altTextAIExecutor{client: server.Client(), baseURL: server.URL}
}

func TestAltTextAIGetAccount(t *testing.T) {
	t.Parallel()

	executor := newAltTextAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/account" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("X-API-Key"); got != "alt-secret" {
			t.Errorf("X-API-Key = %q", got)
		}
		_, _ = io.WriteString(w, `{"name":"Owl","usage":3,"usage_limit":100}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "alt_text_ai.get_account",
		Credentials: altTextAITestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if out.(map[string]any)["name"] != "Owl" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAltTextAIListImages(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newAltTextAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/images" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		gotQuery = r.URL.Query()
		w.Header().Set("current-page", "2")
		w.Header().Set("page-items", "1")
		w.Header().Set("total-pages", "4")
		w.Header().Set("total-count", "7")
		w.Header().Set("link", `<https://alttext.ai/api/v1/images?page=3>; rel="next"`)
		_, _ = io.WriteString(w, `{"images":[{"asset_id":"img_1","alt_text":"A cat"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "alt_text_ai.list_images",
		Credentials: altTextAITestCredentials,
		Input:       map[string]any{"page": float64(2), "limit": float64(1), "url": "https://example.test/cat.png"},
	})
	if err != nil {
		t.Fatalf("list_images: %v", err)
	}
	for name, want := range map[string]string{"page": "2", "limit": "1", "url": "https://example.test/cat.png"} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	payload := out.(map[string]any)
	images := payload["images"].([]any)
	if images[0].(map[string]any)["asset_id"] != "img_1" {
		t.Errorf("images = %#v", images)
	}
	pagination := payload["pagination"].(map[string]any)
	for name, want := range map[string]int{"currentPage": 2, "pageItems": 1, "totalPages": 4, "totalCount": 7} {
		if got := pagination[name]; got != want {
			t.Errorf("pagination %s = %#v, want %d", name, got, want)
		}
	}
	if !strings.Contains(pagination["link"].(string), "page=3") {
		t.Errorf("pagination link = %#v", pagination["link"])
	}
}

func TestAltTextAICreateImage(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newAltTextAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/images" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"asset_id":"img_1","alt_text":"A cat"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "alt_text_ai.create_image",
		Credentials: altTextAITestCredentials,
		Input: map[string]any{
			"url":      "https://example.test/cat.png",
			"asset_id": "img_1",
			"lang":     "en",
			"keywords": []any{"cat"},
		},
	})
	if err != nil {
		t.Fatalf("create_image: %v", err)
	}
	image := gotBody["image"].(map[string]any)
	if image["url"] != "https://example.test/cat.png" || image["asset_id"] != "img_1" {
		t.Errorf("image = %#v", image)
	}
	if gotBody["lang"] != "en" {
		t.Errorf("lang = %#v", gotBody["lang"])
	}
	if _, ok := image["tags"]; ok {
		t.Errorf("image contains tags = %#v, want it omitted", image["tags"])
	}
}

func TestAltTextAIGetImage(t *testing.T) {
	t.Parallel()

	executor := newAltTextAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/images/img_1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"asset_id":"img_1"}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "alt_text_ai.get_image",
		Credentials: altTextAITestCredentials,
		Input:       map[string]any{"asset_id": "img_1"},
	}); err != nil {
		t.Fatalf("get_image: %v", err)
	}
}

func TestAltTextAIGetImageRequiresAssetID(t *testing.T) {
	t.Parallel()

	executor := newAltTextAITestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "alt_text_ai.get_image",
		Credentials: altTextAITestCredentials,
		Input:       map[string]any{},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestAltTextAIScrapePageRequiresURLOrHTML(t *testing.T) {
	t.Parallel()

	executor := newAltTextAITestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "alt_text_ai.scrape_page",
		Credentials: altTextAITestCredentials,
		Input:       map[string]any{},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestAltTextAIScrapePage(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newAltTextAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/images/page_scrape" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"url":"https://example.test","total_processed":1}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "alt_text_ai.scrape_page",
		Credentials: altTextAITestCredentials,
		Input:       map[string]any{"url": "https://example.test", "include_existing": true},
	})
	if err != nil {
		t.Fatalf("scrape_page: %v", err)
	}
	pageScrape := gotBody["page_scrape"].(map[string]any)
	if pageScrape["url"] != "https://example.test" {
		t.Errorf("page_scrape = %#v", pageScrape)
	}
	if gotBody["include_existing"] != true {
		t.Errorf("include_existing = %#v", gotBody["include_existing"])
	}
}

func TestAltTextAIInvalidImagesPayload(t *testing.T) {
	t.Parallel()

	executor := newAltTextAITestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"images":"not an array"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "alt_text_ai.list_images",
		Credentials: altTextAITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAltTextAIUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key alt-secret"}`, "provider_error", http.StatusBadGateway},
		{"unprocessable", http.StatusUnprocessableEntity, `{"errors":{"url":["bad alt-secret url"]}}`, "provider_error", http.StatusUnprocessableEntity},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAltTextAITestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "alt_text_ai.get_account",
				Credentials: altTextAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
			if err != nil && strings.Contains(err.Error(), "alt-secret") {
				t.Errorf("error %q leaks the api key", err)
			}
		})
	}
}

func TestAltTextAICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAltTextAITestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "alt_text_ai.get_account",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
