package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const htmlCssToImageCredentials = `{"apiKey":"secret-key","userId":"user-42"}`

func newHtmlCssToImageTestExecutor(t *testing.T, handler http.HandlerFunc) *htmlCssToImageExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHtmlCssToImageExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHtmlCssToImageCreateImage(t *testing.T) {
	t.Parallel()

	var gotAuth, gotPath string
	var gotBody map[string]any
	executor := newHtmlCssToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("authorization")
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"id":"img-1","url":"https://hcti.io/image/1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "htmlcsstoimage.create_image",
		Input: map[string]any{
			"html": "<h1>Hi</h1>", "css": "h1{color:red}", "viewport_width": float64(800),
			"viewport_height": float64(600), "device_scale": 2.0, "color_scheme": "dark",
			"render_when_ready": true, "full_screen": false, "ms_delay": float64(100), "max_wait_ms": float64(5000),
		},
		Credentials: htmlCssToImageCredentials,
	})
	if err != nil {
		t.Fatalf("create_image: %v", err)
	}
	if want := "Basic " + base64.StdEncoding.EncodeToString([]byte("user-42:secret-key")); gotAuth != want {
		t.Fatalf("authorization = %q, want %q", gotAuth, want)
	}
	if gotPath != "/v1/image" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotBody["html"] != "<h1>Hi</h1>" || gotBody["viewport_width"] != float64(800) || gotBody["color_scheme"] != "dark" {
		t.Fatalf("body = %#v", gotBody)
	}
	if _, ok := gotBody["url"]; ok {
		t.Fatalf("body should not include url: %#v", gotBody)
	}
	payload := out.(map[string]any)
	if payload["id"] != "img-1" || payload["url"] != "https://hcti.io/image/1" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestHtmlCssToImageBatchUsageAndDeletes(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotBody map[string]any
	executor := newHtmlCssToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.EscapedPath()
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		} else {
			gotBody = nil
		}
		switch r.URL.Path {
		case "/v1/image/batch":
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"images":[{"id":"a","url":"https://example.com/a"},{"id":"b","url":"https://example.com/b"}]}`)
			} else {
				_, _ = io.WriteString(w, `{}`)
			}
		case "/v1/usage":
			_, _ = io.WriteString(w, `{"data":{"hour":{"2026-01-01T00:00:00Z":2}},"per_billing_period":[{"total_images":7,"start":"2026-01-01","end":"2026-01-31"}]}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	})

	batch, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "htmlcsstoimage.create_batch_images",
		Input: map[string]any{
			"default_options": map[string]any{"css": "body{}"},
			"variations":      []any{map[string]any{"html": "<p>1</p>"}, map[string]any{"url": "https://example.com"}},
		},
		Credentials: htmlCssToImageCredentials,
	})
	if err != nil {
		t.Fatalf("create_batch_images: %v", err)
	}
	images := batch.(map[string]any)["images"].([]any)
	if len(images) != 2 || images[0].(map[string]any)["id"] != "a" {
		t.Fatalf("images = %#v", images)
	}
	if gotBody["default_options"].(map[string]any)["css"] != "body{}" {
		t.Fatalf("body = %#v", gotBody)
	}

	deleted, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "htmlcsstoimage.delete_image",
		Input:       map[string]any{"image_id": "a/b?x=1"},
		Credentials: htmlCssToImageCredentials,
	})
	if err != nil {
		t.Fatalf("delete_image: %v", err)
	}
	if gotMethod != http.MethodDelete || gotPath != "/v1/image/a%2Fb%3Fx%3D1" {
		t.Fatalf("delete_image request = %s %s", gotMethod, gotPath)
	}
	if deleted.(map[string]any)["image_id"] != "a/b?x=1" {
		t.Fatalf("delete_image result = %#v", deleted)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "htmlcsstoimage.delete_batch_images",
		Input:       map[string]any{"ids": []any{"a", "b"}},
		Credentials: htmlCssToImageCredentials,
	})
	if err != nil {
		t.Fatalf("delete_batch_images: %v", err)
	}
	if gotMethod != http.MethodDelete || gotPath != "/v1/image/batch" || len(gotBody["ids"].([]any)) != 2 {
		t.Fatalf("delete_batch_images request = %s %s %#v", gotMethod, gotPath, gotBody)
	}

	usage, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "htmlcsstoimage.get_usage", Input: map[string]any{}, Credentials: htmlCssToImageCredentials,
	})
	if err != nil {
		t.Fatalf("get_usage: %v", err)
	}
	period := usage.(map[string]any)["per_billing_period"].([]any)
	if len(period) != 1 || period[0].(map[string]any)["total_images"] != float64(7) {
		t.Fatalf("usage = %#v", usage)
	}
}

func TestHtmlCssToImageInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHtmlCssToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing html and url", "htmlcsstoimage.create_image", map[string]any{}},
		{"both html and url", "htmlcsstoimage.create_image", map[string]any{"html": "<p>x</p>", "url": "https://example.com"}},
		{"invalid color scheme", "htmlcsstoimage.create_image", map[string]any{"html": "<p>x</p>", "color_scheme": "purple"}},
		{"viewport below minimum", "htmlcsstoimage.create_image", map[string]any{"html": "<p>x</p>", "viewport_width": float64(0)}},
		{"delay below minimum", "htmlcsstoimage.create_image", map[string]any{"html": "<p>x</p>", "ms_delay": float64(-1)}},
		{"missing image_id", "htmlcsstoimage.delete_image", map[string]any{}},
		{"batch too many ids", "htmlcsstoimage.delete_batch_images", map[string]any{"ids": make([]any, 26)}},
		{"invalid variation", "htmlcsstoimage.create_batch_images", map[string]any{"variations": []any{map[string]any{}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: htmlCssToImageCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHtmlCssToImageCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newHtmlCssToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{
		``, `not json`, `{"apiKey":" "}`, `{"apiKey":"key"}`, `{"apiKey":"key","userId":" "}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "htmlcsstoimage.get_usage", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestHtmlCssToImageUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad secret-key user-42"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"message":"bad html"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newHtmlCssToImageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "htmlcsstoimage.create_image", Input: map[string]any{"html": "<p>x</p>"},
				Credentials: htmlCssToImageCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			if test.name == "unauthorized" {
				var runtimeError *contract.RuntimeError
				if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "secret-key") || strings.Contains(runtimeError.Message, "user-42") {
					t.Fatalf("error leaked secret: %v", err)
				}
			}
		})
	}
}

func TestHtmlCssToImageUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewHtmlCssToImageExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "htmlcsstoimage.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
