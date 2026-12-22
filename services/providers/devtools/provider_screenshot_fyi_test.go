package devtools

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

func screenshotFyiTestExecutor(t *testing.T, handler http.HandlerFunc) *screenshotFyiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScreenshotFyiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func screenshotFyiExecute(executor *screenshotFyiExecutor, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "screenshot_fyi.take_screenshot",
		Input:       input,
		Credentials: credentials,
	})
}

func TestScreenshotFyiExecutorQueries(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := screenshotFyiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/take" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"url":"https://cdn.screenshot.fyi/abc.png"}`)
	})

	out, err := screenshotFyiExecute(executor, map[string]any{
		"url":                  "https://example.com",
		"width":                800,
		"height":               600,
		"fullPage":             true,
		"darkMode":             false,
		"disableCookieBanners": true,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("accessKey") != "secret" || lastQuery.Get("url") != "https://example.com" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("width") != "800" || lastQuery.Get("height") != "600" {
		t.Fatalf("size = %v", lastQuery)
	}
	if lastQuery.Get("fullPage") != "true" || lastQuery.Get("darkMode") != "false" || lastQuery.Get("disableCookieBanners") != "true" {
		t.Fatalf("flags = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok || result["url"] != "https://cdn.screenshot.fyi/abc.png" {
		t.Fatalf("output = %#v", out)
	}
}

func TestScreenshotFyiExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := screenshotFyiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"url": ""},
		{"url": 42},
		{"url": "https://example.com", "width": 1.5},
		{"url": "https://example.com", "height": "600"},
	} {
		_, err := screenshotFyiExecute(executor, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "screenshot_fyi.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestScreenshotFyiExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"bad request", http.StatusBadRequest, `{"error":"invalid url","details":[{"message":"missing scheme"}]}`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := screenshotFyiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := screenshotFyiExecute(executor, map[string]any{"url": "https://example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestScreenshotFyiExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"non-json":   `not json`,
		"missing":    `{}`,
		"empty url":  `{"url":" "}`,
		"array body": `[]`,
		"empty body": ``,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := screenshotFyiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			_, err := screenshotFyiExecute(executor, map[string]any{"url": "https://example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestScreenshotFyiExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := screenshotFyiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := screenshotFyiExecute(executor, map[string]any{"url": "https://example.com"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
