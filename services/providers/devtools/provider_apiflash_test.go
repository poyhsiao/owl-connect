package devtools

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

type apiflashRoundTripFunc func(*http.Request) (*http.Response, error)

func (f apiflashRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

const apiflashTestCredentials = `{"apiKey":"test-key"}`

func newApiflashTestExecutor(t *testing.T, handler http.HandlerFunc) *apiflashExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewApiflashExecutor()
	executor.client, executor.baseURL, executor.AllowPrivateNetwork = server.Client(), server.URL, true

	return executor
}

func TestApiflashCaptureWebsiteScreenshot(t *testing.T) {
	t.Parallel()

	var path string
	var query url.Values
	executor := newApiflashTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.Query()
		w.Header().Set("X-Quota-Limit", "100")
		w.Header().Set("X-Quota-Remaining", "99")
		w.Header().Set("X-Quota-Reset", "1700000000")
		_, _ = w.Write([]byte(`{"url":"https://cdn.example/shot.png","extracted_html":"https://cdn.example/page.html"}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "apiflash.capture_website_screenshot",
		Input: map[string]any{
			"url":       "https://example.com",
			"width":     float64(1280),
			"full_page": true,
			"format":    "png",
		},
		Credentials: apiflashTestCredentials,
	})
	if err != nil {
		t.Fatalf("capture_website_screenshot: %v", err)
	}
	if path != "/v1/urltoimage" {
		t.Fatalf("path = %q", path)
	}
	if query.Get("access_key") != "test-key" || query.Get("url") != "https://example.com" || query.Get("response_type") != "json" {
		t.Fatalf("query = %#v", query)
	}
	if query.Get("width") != "1280" || query.Get("full_page") != "true" {
		t.Fatalf("optional query = %#v", query)
	}
	payload := out.(map[string]any)
	if payload["url"] != "https://cdn.example/shot.png" || payload["extracted_html"] != "https://cdn.example/page.html" {
		t.Fatalf("payload = %#v", payload)
	}
	quota := payload["quota"].(map[string]any)
	if quota["limit"] != 100 || quota["remaining"] != 99 {
		t.Fatalf("quota = %#v", quota)
	}
}

func TestApiflashGetQuotaInformation(t *testing.T) {
	t.Parallel()

	executor := newApiflashTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/urltoimage/quota" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"limit":10,"remaining":7,"reset":123}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiflash.get_quota_information",
		Credentials: apiflashTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_quota_information: %v", err)
	}
	payload := out.(map[string]any)
	if payload["limit"] != 10 || payload["remaining"] != 7 || payload["reset"] != 123 {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestApiflashGetScreenshotMetadata(t *testing.T) {
	t.Parallel()

	var method string
	executor := newApiflashTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", "12")
		w.Header().Set("ETag", `"abc"`)
	})
	target := executor.baseURL + "/shot.png"

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "apiflash.get_screenshot_metadata",
		Input:    map[string]any{"url": target},
	})
	if err != nil {
		t.Fatalf("get_screenshot_metadata: %v", err)
	}
	if method != http.MethodHead {
		t.Fatalf("method = %q", method)
	}
	payload := out.(map[string]any)
	if payload["content_type"] != "image/png" || payload["content_length"] != 12 || payload["etag"] != `"abc"` {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestApiflashMetadataRedirectToPrivateBlocked(t *testing.T) {
	t.Parallel()

	var reachedPrivate bool
	executor := NewApiflashExecutor()
	executor.AllowPrivateNetwork = false
	executor.client = &http.Client{Transport: apiflashRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Hostname() != "public.example" {
			reachedPrivate = true
			return nil, io.ErrUnexpectedEOF
		}
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"http://127.0.0.1:9/private"}},
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    req,
		}, nil
	})}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "apiflash.get_screenshot_metadata",
		Input:    map[string]any{"url": "https://public.example/start"},
	})
	if err == nil {
		t.Fatal("expected redirect to private address to be blocked")
	}
	if reachedPrivate {
		t.Fatal("request followed redirect into private address")
	}
}

func TestApiflashInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newApiflashTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"apiflash.capture_website_screenshot", map[string]any{}},
		{"apiflash.capture_website_screenshot", map[string]any{"url": "https://example.com", "transparent": true}},
		{"apiflash.capture_website_screenshot", map[string]any{"url": "https://example.com", "element_overlap": true}},
		{"apiflash.get_screenshot_metadata", map[string]any{"url": "ftp://example.com"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: apiflashTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestApiflashUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newApiflashTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiflash.capture_website_screenshot",
		Input:       map[string]any{"url": "https://example.com"},
		Credentials: apiflashTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestApiflashCredentialError(t *testing.T) {
	t.Parallel()

	executor := newApiflashTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "apiflash.get_quota_information",
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
