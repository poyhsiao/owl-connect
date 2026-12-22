package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const htmlToImageTestCredentials = `{"apiKey":"test-key"}`

func newHtmlToImageTestExecutor(t *testing.T, handler http.HandlerFunc) *htmlToImageExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHtmlToImageExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHtmlToImageConvert(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotBody map[string]any
	executor := newHtmlToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		if r.Method != http.MethodPost || r.URL.Path != "/api/html" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"success":true,"credits_remaining":9,"id":"img-1","url":"https://cdn.example.com/img-1.png"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "html_to_image.convert_html_to_image",
		Input: map[string]any{
			"html": "<h1>Hi</h1>", "css": "h1{color:red}", "width": float64(800), "height": float64(600),
			"fullpage": true, "dpi": float64(2), "wait_for_selector": "#ready", "ms_delay": float64(100),
		},
		Credentials: htmlToImageTestCredentials,
	})
	if err != nil {
		t.Fatalf("convert_html_to_image: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("x-api-key = %q", gotKey)
	}
	if gotBody["html"] != "<h1>Hi</h1>" || gotBody["css"] != "h1{color:red}" || gotBody["width"] != float64(800) {
		t.Fatalf("body = %#v", gotBody)
	}
	if gotBody["dpi"] != float64(1) {
		t.Fatalf("dpi = %#v, want 1 for fullpage", gotBody["dpi"])
	}
	payload := out.(map[string]any)
	if payload["id"] != "img-1" || payload["credits_remaining"] != 9 || payload["url"] != "https://cdn.example.com/img-1.png" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestHtmlToImageScreenshot(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newHtmlToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/screenshot" {
			t.Errorf("path = %q", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"success":true,"id":"img-2","url":"https://cdn.example.com/img-2.png"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "html_to_image.capture_website_screenshot",
		Input: map[string]any{
			"url": "https://example.com", "selector": "#main", "dpi": float64(3), "fullpage": false,
		},
		Credentials: htmlToImageTestCredentials,
	})
	if err != nil {
		t.Fatalf("capture_website_screenshot: %v", err)
	}
	if gotBody["url"] != "https://example.com" || gotBody["selector"] != "#main" || gotBody["dpi"] != float64(3) {
		t.Fatalf("body = %#v", gotBody)
	}
	if _, ok := gotBody["fullpage"]; !ok || gotBody["fullpage"] != false {
		t.Fatalf("fullpage = %#v", gotBody["fullpage"])
	}
}

func TestHtmlToImageInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHtmlToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing html", map[string]any{}},
		{"non-integer width", map[string]any{"html": "<p>x</p>", "width": 1.5}},
		{"non-integer delay", map[string]any{"html": "<p>x</p>", "ms_delay": "x"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "html_to_image.convert_html_to_image", Input: test.input, Credentials: htmlToImageTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "html_to_image.capture_website_screenshot", Input: map[string]any{}, Credentials: htmlToImageTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestHtmlToImageMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"empty body", ``},
		{"non-object", `[]`},
		{"unsuccessful", `{"success":false,"message":"bad html"}`},
		{"missing id and url", `{"success":true}`},
		{"missing url", `{"success":true,"id":"x"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newHtmlToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "html_to_image.convert_html_to_image", Input: map[string]any{"html": "<p>x</p>"},
				Credentials: htmlToImageTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestHtmlToImageUpstreamErrors(t *testing.T) {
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
		{"bad request", http.StatusBadRequest, `{"message":"bad html"}`, "provider_error", 400},
		{"not found", http.StatusNotFound, `{"title":"missing"}`, "provider_error", 502},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newHtmlToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "html_to_image.convert_html_to_image", Input: map[string]any{"html": "<p>x</p>"},
				Credentials: htmlToImageTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestHtmlToImageCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newHtmlToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "html_to_image.convert_html_to_image", Input: map[string]any{"html": "<p>x</p>"},
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestHtmlToImageUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewHtmlToImageExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "html_to_image.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
