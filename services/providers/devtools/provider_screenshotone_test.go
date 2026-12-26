package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const screenshotoneTestCredentials = `{"apiKey":"so-secret"}`

func newScreenshotoneTestExecutor(t *testing.T, handler http.HandlerFunc) *screenshotoneExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	upload := func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, _ string) (*models.FileRecord, error) {
		return &models.FileRecord{ID: 7, Filename: filename, Size: int64(len(body))}, nil
	}
	executor := NewScreenshotOneExecutor(upload)
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestScreenshotoneActions(t *testing.T) {
	t.Parallel()

	executor := newScreenshotoneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/usage":
			if r.URL.Query().Get("access_key") != "so-secret" {
				t.Errorf("access_key = %s", r.URL.Query().Get("access_key"))
			}
			_, _ = w.Write([]byte(`{"total":100,"used":1,"available":99,"concurrency":{"limit":2,"remaining":2,"reset":10}}`))
		case "/devices":
			_, _ = w.Write([]byte(`{"devices":[{"id":"d1"}]}`))
		case "/take", "/animate":
			raw, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(raw), `"access_key":"so-secret"`) {
				t.Errorf("body = %s", raw)
			}
			if r.URL.Path == "/take" && strings.Contains(string(raw), `"response_type":"json"`) {
				_, _ = w.Write([]byte(`{"cache_url":"https://cache.example.com/a.png"}`))
				return
			}
			w.Header().Set("content-type", "image/png")
			_, _ = w.Write([]byte{0x89, 0x50, 0x4e, 0x47})
		case "/bulk":
			_, _ = w.Write([]byte(`{"responses":[{"url":"https://example.com"}]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.get_usage", Credentials: screenshotoneTestCredentials,
	})
	if err != nil || out.(map[string]any)["total"] != float64(100) {
		t.Fatalf("get_usage = %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.list_devices", Credentials: screenshotoneTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["devices"].([]any)) != 1 {
		t.Fatalf("list_devices = %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.take_screenshot", Credentials: screenshotoneTestCredentials,
		Input: map[string]any{"url": "https://example.com"},
	})
	if err != nil || out.(map[string]any)["file"].(map[string]any)["fileId"] != "7" {
		t.Fatalf("take_screenshot = %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.take_screenshot", Credentials: screenshotoneTestCredentials,
		Input: map[string]any{"url": "https://example.com", "cache": true, "response_type": "json"},
	})
	if err != nil || out.(map[string]any)["cache_url"] != "https://cache.example.com/a.png" {
		t.Fatalf("take_screenshot json = %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.take_animated_screenshot", Credentials: screenshotoneTestCredentials,
		Input: map[string]any{"url": "https://example.com", "format": "gif"},
	})
	if err != nil || out.(map[string]any)["file"].(map[string]any)["fileId"] != "7" {
		t.Fatalf("take_animated_screenshot = %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.take_bulk_screenshots", Credentials: screenshotoneTestCredentials,
		Input: map[string]any{"requests": []any{map[string]any{"url": "https://example.com"}}},
	})
	if err != nil || out.(map[string]any)["responses"] == nil {
		t.Fatalf("take_bulk_screenshots = %#v, %v", out, err)
	}
}

func TestScreenshotoneValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newScreenshotoneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_message":"bad so-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.get_usage", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.take_screenshot", Credentials: screenshotoneTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.take_animated_screenshot", Credentials: screenshotoneTestCredentials,
		Input: map[string]any{"url": "https://example.com", "width": 100, "clip_x": 1},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.take_bulk_screenshots", Credentials: screenshotoneTestCredentials,
		Input: map[string]any{"optimize": true, "requests": []any{map[string]any{"url": "https://example.com"}}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.get_usage", Credentials: screenshotoneTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "so-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotone.unknown", Credentials: screenshotoneTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
