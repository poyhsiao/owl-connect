package devtools

import (
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const opengraphIOCredentials = `{"apiKey":"ogio-secret"}`

func newOpengraphIOTestExecutor(t *testing.T, handler http.HandlerFunc) *opengraphIOExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpengraphIOExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOpengraphIOActions(t *testing.T) {
	t.Parallel()

	executor := newOpengraphIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("app_id") != "ogio-secret" {
			t.Errorf("missing app_id")
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/1.1/site/"):
			_, _ = w.Write([]byte(`{"hybridGraph":{"title":"Example"},"cached":true,"requestInfo":{"host":"example.com","responseCode":200}}`))
		case strings.HasPrefix(r.URL.Path, "/api/1.1/scrape/"):
			_, _ = w.Write([]byte(`{"htmlContent":"<html>hello</html>"}`))
		case strings.HasPrefix(r.URL.Path, "/api/1.1/screenshot/"):
			_, _ = w.Write([]byte(`{"screenshotUrl":"https://example.com/shot.png","dimensions":{"width":800,"height":600}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"missing"}`))
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"opengraph_io.extract_site", map[string]any{"site": "https://example.com", "cacheOk": true, "maxCacheAge": 60}},
		{"opengraph_io.scrape_site", map[string]any{"site": "https://example.com", "scrape": map[string]any{"selectors": []any{"h1"}}}},
		{"opengraph_io.scrape_url", map[string]any{"url": "https://example.com", "fullRender": true}},
		{"opengraph_io.capture_screenshot", map[string]any{"url": "https://example.com", "format": "png", "quality": 90, "fullPage": true}},
	} {
		out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: opengraphIOCredentials,
		})
		if err != nil || out == nil {
			t.Fatalf("%s: %v, out=%v", tc.action, err, out)
		}
	}

	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "opengraph_io.extract_site", Input: map[string]any{"site": "https://example.com"}, Credentials: opengraphIOCredentials,
	})
	if err != nil || out.(map[string]any)["hybridGraph"].(map[string]any)["title"] != "Example" {
		t.Fatalf("extract_site normalized = %v, %v", out, err)
	}
}

func TestOpengraphIOValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpengraphIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_message":"ogio-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"opengraph_io.extract_site", map[string]any{}},
		{"opengraph_io.scrape_site", map[string]any{"site": "not-a-url"}},
		{"opengraph_io.scrape_url", map[string]any{}},
		{"opengraph_io.capture_screenshot", map[string]any{}},
	} {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: opengraphIOCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: "opengraph_io.extract_site", Input: map[string]any{"site": "https://example.com"}, Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "opengraph_io.extract_site", Input: map[string]any{"site": "https://example.com"}, Credentials: opengraphIOCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ogio-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "opengraph_io.unknown", Credentials: opengraphIOCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpengraphIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "opengraph_io.extract_site", Input: map[string]any{"site": "https://example.com"}, Credentials: opengraphIOCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
