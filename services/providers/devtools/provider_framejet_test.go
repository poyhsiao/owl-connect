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

func framejetTestExecutor(t *testing.T, handler http.HandlerFunc) (*framejetExecutor, *int) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	calls := 0
	upload := func(_ context.Context, _ *models.RuntimeToken, _ string, _ []byte, _ string) (*models.FileRecord, error) {
		calls++
		mime := "image/png"
		return &models.FileRecord{ID: 99, Filename: "framejet-screenshot.png", Mime: &mime, Size: 8}, nil
	}
	executor := NewFramejetExecutor(upload)
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor, &calls
}

func framejetExecute(executor *framejetExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFramejetCreateSignedURL(t *testing.T) {
	t.Parallel()
	var path, key string
	executor, _ := framejetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, key = r.URL.Path, r.Header.Get("x-api-key")
		_, _ = io.WriteString(w, `{"key_id":"kid1","signing_secret":"signing-secret"}`)
	})

	out, err := framejetExecute(executor, "framejet.create_signed_url", map[string]any{
		"url":        "https://example.com",
		"expires_in": float64(3600),
		"format":     "png",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/v1/signing-key" || key != "secret" {
		t.Fatalf("request = %s key=%q", path, key)
	}
	signed, ok := out.(map[string]any)["signed_url"].(string)
	if !ok || !strings.Contains(signed, "key_id=kid1") || !strings.Contains(signed, "&sig=") {
		t.Fatalf("signed_url = %#v", out)
	}
}

func TestFramejetTakeScreenshot(t *testing.T) {
	t.Parallel()
	var path, key string
	var query map[string][]string
	executor, uploads := framejetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, key, query = r.URL.Path, r.Header.Get("x-api-key"), r.URL.Query()
		w.Header().Set("content-type", "image/png")
		w.Header().Set("x-framejet-cache", "HIT")
		w.Header().Set("x-framejet-remaining", "7")
		_, _ = w.Write([]byte("PNGDATA"))
	})

	out, err := framejetExecute(executor, "framejet.take_screenshot", map[string]any{
		"url": "https://example.com", "width": float64(1280), "values": []any{"a", "b"},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/v1/take" || key != "secret" || *uploads != 1 {
		t.Fatalf("request = %s key=%q uploads=%d", path, key, *uploads)
	}
	if query["url"][0] != "https://example.com" || query["values"][0] != "a|b" {
		t.Fatalf("query = %#v", query)
	}
	if out.(map[string]any)["cache"] != "HIT" || out.(map[string]any)["remaining"] != 7 {
		t.Fatalf("output = %#v", out)
	}
	file := out.(map[string]any)["file"].(map[string]any)
	if file["fileId"] != "99" || file["mimeType"] != "image/png" {
		t.Fatalf("file = %#v", file)
	}
}

func TestFramejetValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor, _ := framejetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	_, err := framejetExecute(executor, "framejet.take_screenshot", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = framejetExecute(executor, "framejet.take_screenshot", map[string]any{
		"url": "https://example.com", "values": strings.Repeat("a", 1001),
	}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = framejetExecute(executor, "framejet.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = framejetExecute(executor, "framejet.take_screenshot", map[string]any{"url": "https://example.com"}, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		{http.StatusPaymentRequired, `{"error":"quota exceeded","code":"QUOTA"}`, "insufficient_credit"},
		{http.StatusUnauthorized, `{"error":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"error":"invalid url"}`, "invalid_input"},
	} {
		executor, _ := framejetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := framejetExecute(executor, "framejet.take_screenshot", map[string]any{"url": "https://example.com"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
